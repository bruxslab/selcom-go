// Example: create a checkout order and receive the payment webhook.
//
//	SELCOM_BASE_URL=https://apigw.selcommobile.com SELCOM_API_KEY=... \
//	SELCOM_API_SECRET=... SELCOM_VENDOR=... go run ./example
package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/bruxslab/selcom-go/selcom"
)

func main() {
	client, err := selcom.New(
		os.Getenv("SELCOM_BASE_URL"),
		os.Getenv("SELCOM_API_KEY"),
		os.Getenv("SELCOM_API_SECRET"),
	)
	if err != nil {
		log.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	orderID := fmt.Sprintf("ORD-%d", time.Now().Unix())
	order, _, err := client.Checkout.CreateOrderMinimal(ctx, selcom.CreateOrderMinimalRequest{
		Vendor:     os.Getenv("SELCOM_VENDOR"),
		OrderID:    orderID,
		BuyerEmail: "buyer@example.com",
		BuyerName:  "John Doe",
		BuyerPhone: "255700000000",
		Amount:     5000,
		Currency:   "TZS",
		NoOfItems:  1,
		OrderOptions: selcom.OrderOptions{
			WebhookURL:    "https://your-domain.example/selcom/webhook",
			RedirectURL:   "https://your-domain.example/thanks",
			ExpiryMinutes: 60,
		},
	})
	if err != nil {
		log.Fatalf("create order: %v", err)
	}
	payURL, _ := order.GatewayURL()
	fmt.Println("Send the buyer to:", payURL)

	// Receive Selcom's payment notification.
	http.Handle("/selcom/webhook", selcom.WebhookHandler(os.Getenv("SELCOM_API_SECRET"),
		func(ctx context.Context, ev *selcom.WebhookEvent) error {
			// Confirm with Selcom before fulfilling, and ignore repeats.
			st, _, err := client.Checkout.OrderStatus(ctx, ev.OrderID)
			if err != nil || len(st) == 0 || st[0].PaymentStatus != "COMPLETED" {
				return fmt.Errorf("order %s not confirmed: %v", ev.OrderID, err)
			}
			log.Printf("paid: order=%s transid=%s amount=%s", ev.OrderID, ev.TransID, ev.Amount)
			return nil
		}))
	log.Fatal(http.ListenAndServe(":8080", nil))
}
