package selcom

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
)

// Payment methods accepted by CreateOrder (comma-separated).
const (
	PaymentAll             = "ALL"
	PaymentMasterpass      = "MASTERPASS"
	PaymentCard            = "CARD"
	PaymentMobileMoneyPull = "MOBILEMONEYPULL"
)

// CheckoutService wraps the /v1/checkout endpoints.
type CheckoutService struct{ c *Client }

// Address is a billing or shipping address.
type Address struct {
	FirstName       string
	LastName        string
	Address1        string
	Address2        string
	City            string
	StateOrRegion   string
	PostcodeOrPOBox string
	Country         string
	Phone           string
}

func (a Address) fields(prefix string, f Fields) Fields {
	return f.
		Add(prefix+".firstname", a.FirstName).
		Add(prefix+".lastname", a.LastName).
		Add(prefix+".address_1", a.Address1).
		AddIf(prefix+".address_2", a.Address2).
		Add(prefix+".city", a.City).
		Add(prefix+".state_or_region", a.StateOrRegion).
		Add(prefix+".postcode_or_pobox", a.PostcodeOrPOBox).
		Add(prefix+".country", a.Country).
		Add(prefix+".phone", a.Phone)
}

// OrderOptions are the optional settings shared by CreateOrder and
// CreateOrderMinimal. URLs are given in plain form; they are Base64-encoded
// automatically, as Selcom requires.
type OrderOptions struct {
	RedirectURL     string
	CancelURL       string
	WebhookURL      string
	BuyerRemarks    string
	MerchantRemarks string
	HeaderColour    string
	LinkColour      string
	ButtonColour    string
	ExpiryMinutes   int
}

func (o OrderOptions) fields(f Fields) Fields {
	return f.
		AddIf("redirect_url", b64(o.RedirectURL)).
		AddIf("cancel_url", b64(o.CancelURL)).
		AddIf("webhook", b64(o.WebhookURL)).
		AddIf("buyer_remarks", o.BuyerRemarks).
		AddIf("merchant_remarks", o.MerchantRemarks).
		AddIf("header_colour", o.HeaderColour).
		AddIf("link_colour", o.LinkColour).
		AddIf("button_colour", o.ButtonColour).
		AddIf("expiry", o.ExpiryMinutes)
}

// CreateOrderMinimalRequest is for orders paid by mobile money only, with no
// billing details.
type CreateOrderMinimalRequest struct {
	Vendor     string
	OrderID    string
	BuyerEmail string
	BuyerName  string
	BuyerPhone string // e.g. 255700000000
	Amount     int64
	Currency   string // e.g. TZS
	NoOfItems  int
	OrderOptions
}

// CreateOrderRequest is a full order, which also allows card payments.
type CreateOrderRequest struct {
	Vendor           string
	OrderID          string
	BuyerEmail       string
	BuyerName        string
	BuyerUserID      string // optional; your own customer id, used for stored cards
	BuyerPhone       string
	GatewayBuyerUUID string // optional; returned by an earlier order for this buyer
	Amount           int64
	Currency         string
	PaymentMethods   []string // e.g. []string{PaymentAll}
	Billing          Address
	Shipping         *Address // optional
	NoOfItems        int
	OrderOptions
}

// OrderCreated is the data returned when an order is created.
type OrderCreated struct {
	GatewayBuyerUUID  string `json:"gateway_buyer_uuid"`
	PaymentToken      string `json:"payment_token"`
	QR                string `json:"qr"`
	PaymentGatewayURL string `json:"payment_gateway_url"` // Base64-encoded
}

// GatewayURL returns the decoded payment page URL to send the buyer to.
func (o OrderCreated) GatewayURL() (string, error) {
	b, err := base64.StdEncoding.DecodeString(o.PaymentGatewayURL)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// CreateOrderMinimal calls POST /v1/checkout/create-order-minimal.
func (s *CheckoutService) CreateOrderMinimal(ctx context.Context, r CreateOrderMinimalRequest) (*OrderCreated, *Response, error) {
	f := Fields{}.
		Add("vendor", r.Vendor).
		Add("order_id", r.OrderID).
		Add("buyer_email", r.BuyerEmail).
		Add("buyer_name", r.BuyerName).
		Add("buyer_phone", r.BuyerPhone).
		Add("amount", r.Amount).
		Add("currency", r.Currency).
		Add("no_of_items", r.NoOfItems)
	f = r.OrderOptions.fields(f)
	return createOrder(ctx, s.c, "/v1/checkout/create-order-minimal", f)
}

// CreateOrder calls POST /v1/checkout/create-order.
func (s *CheckoutService) CreateOrder(ctx context.Context, r CreateOrderRequest) (*OrderCreated, *Response, error) {
	methods := r.PaymentMethods
	if len(methods) == 0 {
		methods = []string{PaymentAll}
	}
	f := Fields{}.
		Add("vendor", r.Vendor).
		Add("order_id", r.OrderID).
		Add("buyer_email", r.BuyerEmail).
		Add("buyer_name", r.BuyerName).
		AddIf("buyer_userid", r.BuyerUserID).
		Add("buyer_phone", r.BuyerPhone).
		AddIf("gateway_buyer_uuid", r.GatewayBuyerUUID).
		Add("amount", r.Amount).
		Add("currency", r.Currency).
		Add("payment_methods", strings.Join(methods, ","))
	f = r.Billing.fields("billing", f)
	if r.Shipping != nil {
		f = r.Shipping.fields("shipping", f)
	}
	f = f.Add("no_of_items", r.NoOfItems)
	f = r.OrderOptions.fields(f)
	return createOrder(ctx, s.c, "/v1/checkout/create-order", f)
}

func createOrder(ctx context.Context, c *Client, path string, f Fields) (*OrderCreated, *Response, error) {
	resp, err := c.Post(ctx, path, f)
	if err != nil {
		return nil, resp, err
	}
	var data []OrderCreated
	if err := resp.DecodeData(&data); err != nil {
		return nil, resp, err
	}
	if len(data) == 0 {
		return nil, resp, errors.New("selcom: order created but no data returned")
	}
	return &data[0], resp, nil
}

// CancelOrder calls DELETE /v1/checkout/cancel-order.
func (s *CheckoutService) CancelOrder(ctx context.Context, orderID string) (*Response, error) {
	return s.c.Delete(ctx, "/v1/checkout/cancel-order", Fields{}.Add("order_id", orderID))
}

// OrderStatus is one entry returned by order-status.
type OrderStatus struct {
	OrderID       string     `json:"order_id"`
	CreationDate  string     `json:"creation_date"`
	Amount        FlexString `json:"amount"`
	PaymentStatus string     `json:"payment_status"` // e.g. PENDING, COMPLETED, CANCEL
	TransID       string     `json:"transid"`
	Channel       string     `json:"channel"`
	Reference     string     `json:"reference"`
	Phone         string     `json:"phone"`
	MSISDN        string     `json:"msisdn"`
}

// OrderStatus calls GET /v1/checkout/order-status.
func (s *CheckoutService) OrderStatus(ctx context.Context, orderID string) ([]OrderStatus, *Response, error) {
	var out []OrderStatus
	resp, err := getInto(ctx, s.c, "/v1/checkout/order-status", Fields{}.Add("order_id", orderID), &out)
	return out, resp, err
}

// OrderSummary is one entry returned by list-orders.
type OrderSummary struct {
	OrderID       string     `json:"order_id"`
	CreationDate  string     `json:"creation_date"`
	Amount        FlexString `json:"amount"`
	PaymentStatus string     `json:"payment_status"`
}

// ListOrders calls GET /v1/checkout/list-orders. Dates are YYYY-MM-DD.
func (s *CheckoutService) ListOrders(ctx context.Context, fromDate, toDate string) ([]OrderSummary, *Response, error) {
	var out []OrderSummary
	f := Fields{}.Add("fromdate", fromDate).Add("todate", toDate)
	resp, err := getInto(ctx, s.c, "/v1/checkout/list-orders", f, &out)
	return out, resp, err
}

// StoredCard is a card saved for a buyer.
type StoredCard struct {
	ID           FlexString `json:"id"`
	MaskedCard   string     `json:"masked_card"`
	CreationDate string     `json:"creation_date"`
	CardToken    string     `json:"card_token"`
	Name         string     `json:"name"`
	CardType     string     `json:"card_type"`
}

// StoredCards calls GET /v1/checkout/stored-cards.
func (s *CheckoutService) StoredCards(ctx context.Context, buyerUserID, gatewayBuyerUUID string) ([]StoredCard, *Response, error) {
	var out []StoredCard
	f := Fields{}.Add("buyer_userid", buyerUserID).Add("gateway_buyer_uuid", gatewayBuyerUUID)
	resp, err := getInto(ctx, s.c, "/v1/checkout/stored-cards", f, &out)
	return out, resp, err
}

// DeleteCard calls DELETE /v1/checkout/delete-card.
func (s *CheckoutService) DeleteCard(ctx context.Context, cardID, gatewayBuyerUUID string) (*Response, error) {
	f := Fields{}.Add("id", cardID).Add("gateway_buyer_uuid", gatewayBuyerUUID)
	return s.c.Delete(ctx, "/v1/checkout/delete-card", f)
}

// CardPaymentRequest charges a stored card for an existing order.
type CardPaymentRequest struct {
	TransID          string
	Vendor           string
	OrderID          string
	CardToken        string
	BuyerUserID      string
	GatewayBuyerUUID string
}

// CardPayment calls POST /v1/checkout/card-payment. A pending result
// (resultcode 111) is normal; the final status arrives by webhook.
func (s *CheckoutService) CardPayment(ctx context.Context, r CardPaymentRequest) (*Response, error) {
	f := Fields{}.
		Add("transid", r.TransID).
		Add("vendor", r.Vendor).
		Add("order_id", r.OrderID).
		Add("card_token", r.CardToken).
		Add("buyer_userid", r.BuyerUserID).
		Add("gateway_buyer_uuid", r.GatewayBuyerUUID)
	return s.c.Post(ctx, "/v1/checkout/card-payment", f)
}

// WalletPayment calls POST /v1/checkout/wallet-payment, which sends a
// mobile-money payment prompt (USSD push) to msisdn for an existing order.
func (s *CheckoutService) WalletPayment(ctx context.Context, transID, orderID, msisdn string) (*Response, error) {
	f := Fields{}.Add("transid", transID).Add("order_id", orderID).Add("msisdn", msisdn)
	return s.c.Post(ctx, "/v1/checkout/wallet-payment", f)
}

// CreateTillAlias calls POST /v1/checkout/create-till-alias and returns the alias.
func (s *CheckoutService) CreateTillAlias(ctx context.Context, vendor, name, memo string) (string, *Response, error) {
	f := Fields{}.Add("vendor", vendor).Add("name", name).Add("memo", memo)
	resp, err := s.c.Post(ctx, "/v1/checkout/create-till-alias", f)
	if err != nil {
		return "", resp, err
	}
	var data []struct {
		TillAlias FlexString `json:"till_alias"`
	}
	if err := resp.DecodeData(&data); err != nil || len(data) == 0 {
		return "", resp, err
	}
	return data[0].TillAlias.String(), resp, nil
}

// POSPaymentRequest starts a payment on a Selcom POS terminal.
type POSPaymentRequest struct {
	Currency      string
	Amount        int64
	PaymentMethod string // optional: "MOBILEMONEY" or "CARD"
	MSISDN        string // required when PaymentMethod is MOBILEMONEY
	InvoiceNo     string // optional
}

// InitiatePOSPayment calls POST /v1/checkout/initiate-pos-payment.
func (s *CheckoutService) InitiatePOSPayment(ctx context.Context, r POSPaymentRequest) (*Response, error) {
	if r.PaymentMethod == "MOBILEMONEY" && r.MSISDN == "" {
		return nil, errors.New("selcom: MSISDN is required for MOBILEMONEY")
	}
	f := Fields{}.
		Add("currency", r.Currency).
		Add("amount", r.Amount).
		AddIf("payment_method", r.PaymentMethod).
		AddIf("msisdn", r.MSISDN).
		AddIf("invoice_no", r.InvoiceNo)
	return s.c.Post(ctx, "/v1/checkout/initiate-pos-payment", f)
}

// POSPaymentStatus is the result of a POS payment.
type POSPaymentStatus struct {
	InvoiceNo     string     `json:"invoice_no"`
	CardNumber    string     `json:"card_number"`
	PaymentMethod string     `json:"payment_method"`
	PayerMobile   string     `json:"payer_mobile"`
	Amount        FlexString `json:"amount"`
	Currency      string     `json:"currency"`
	Channel       string     `json:"channel"`
	TransID       string     `json:"transid"`
	Reference     string     `json:"reference"`
}

// POSPaymentStatus calls GET /v1/checkout/pos-payment-status.
func (s *CheckoutService) POSPaymentStatus(ctx context.Context, invoiceNo string) ([]POSPaymentStatus, *Response, error) {
	var out []POSPaymentStatus
	resp, err := getInto(ctx, s.c, "/v1/checkout/pos-payment-status", Fields{}.Add("invoice_no", invoiceNo), &out)
	return out, resp, err
}

func getInto(ctx context.Context, c *Client, path string, f Fields, v any) (*Response, error) {
	resp, err := c.Get(ctx, path, f)
	if err != nil {
		return resp, err
	}
	return resp, resp.DecodeData(v)
}

func b64(s string) string {
	if s == "" {
		return ""
	}
	return base64.StdEncoding.EncodeToString([]byte(s))
}
