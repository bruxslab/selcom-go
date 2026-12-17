package tests

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"github.com/bruxslab/selcom-go/selcom"
	"testing"
)

func TestCreateOrderMinimal(t *testing.T) {
	var got captured
	srv := fakeServer(t, 200, okReply, &got)
	c := newTestClient(t, srv.URL)

	order, resp, err := c.Checkout.CreateOrderMinimal(context.Background(), selcom.CreateOrderMinimalRequest{
		Vendor: "VENDORTILL", OrderID: "1218d5Qb", BuyerEmail: "john@example.com", BuyerName: "John Joh",
		BuyerPhone: "255682555555", Amount: 8000, Currency: "TZS", NoOfItems: 1,
		OrderOptions: selcom.OrderOptions{WebhookURL: "https://shop.example/hook", BuyerRemarks: "None", ExpiryMinutes: 60},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.path != "/v1/checkout/create-order-minimal" {
		t.Errorf("path = %s", got.path)
	}
	wantSigned := "vendor,order_id,buyer_email,buyer_name,buyer_phone,amount,currency,no_of_items,webhook,buyer_remarks,expiry"
	if s := got.header.Get("Signed-Fields"); s != wantSigned {
		t.Errorf("signed = %s", s)
	}
	var body map[string]any
	json.Unmarshal([]byte(got.body), &body)
	if body["webhook"] != base64.StdEncoding.EncodeToString([]byte("https://shop.example/hook")) {
		t.Errorf("webhook not base64-encoded: %v", body["webhook"])
	}
	if _, ok := body["cancel_url"]; ok {
		t.Errorf("empty optional field was sent")
	}
	u, _ := order.GatewayURL()
	if u != "https://example.com/pay" || order.PaymentToken != "80008000" || !resp.IsSuccess() {
		t.Errorf("order = %+v url=%s", order, u)
	}
}

func TestCreateOrderFlattensAddresses(t *testing.T) {
	var got captured
	srv := fakeServer(t, 200, okReply, &got)
	c := newTestClient(t, srv.URL)
	_, _, err := c.Checkout.CreateOrder(context.Background(), selcom.CreateOrderRequest{
		Vendor: "V", OrderID: "O1", BuyerEmail: "e", BuyerName: "n", BuyerPhone: "255", Amount: 1000,
		Currency: "TZS", NoOfItems: 2,
		PaymentMethods: []string{selcom.PaymentCard, selcom.PaymentMobileMoneyPull},
		Billing: selcom.Address{FirstName: "Asha", LastName: "M", Address1: "Plot 1", City: "Dar es Salaam",
			StateOrRegion: "Dar", PostcodeOrPOBox: "123", Country: "TZ", Phone: "255"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "vendor,order_id,buyer_email,buyer_name,buyer_phone,amount,currency,payment_methods," +
		"billing.firstname,billing.lastname,billing.address_1,billing.city,billing.state_or_region," +
		"billing.postcode_or_pobox,billing.country,billing.phone,no_of_items"
	if s := got.header.Get("Signed-Fields"); s != want {
		t.Errorf("signed =\n%s\nwant\n%s", s, want)
	}
	var body map[string]any
	json.Unmarshal([]byte(got.body), &body)
	if body["payment_methods"] != "CARD,MOBILEMONEYPULL" || body["billing.city"] != "Dar es Salaam" {
		t.Errorf("body = %s", got.body)
	}
}

func TestOrderStatusAndCancel(t *testing.T) {
	var got captured
	srv := fakeServer(t, 200, `{"resultcode":"000","result":"SUCCESS","data":[{"order_id":"O1","amount":"1000","payment_status":"PENDING"}]}`, &got)
	c := newTestClient(t, srv.URL)

	st, _, err := c.Checkout.OrderStatus(context.Background(), "O1")
	if err != nil || len(st) != 1 || st[0].PaymentStatus != "PENDING" || st[0].Amount != "1000" {
		t.Fatalf("st=%+v err=%v", st, err)
	}
	if got.method != "GET" || got.rawQuery != "order_id=O1" {
		t.Errorf("%s ?%s", got.method, got.rawQuery)
	}

	if _, err := c.Checkout.CancelOrder(context.Background(), "O1"); err != nil {
		t.Fatal(err)
	}
	if got.method != "DELETE" || got.path != "/v1/checkout/cancel-order" || got.rawQuery != "order_id=O1" {
		t.Errorf("%s %s ?%s", got.method, got.path, got.rawQuery)
	}
}

func TestPOSPaymentNeedsMSISDN(t *testing.T) {
	c := newTestClient(t, "http://unused")
	_, err := c.Checkout.InitiatePOSPayment(context.Background(), selcom.POSPaymentRequest{Currency: "TZS", Amount: 5000, PaymentMethod: "MOBILEMONEY"})
	if err == nil {
		t.Fatal("expected error")
	}
}
