# selcom-go

Go client for the Selcom API Gateway: request signing (HS256 and RS256),
typed services, structured errors and verification of inbound callbacks.

```go
import "github.com/bruxslab/selcom-go/selcom"

client, err := selcom.New("https://apigw.selcommobile.com", apiKey, apiSecret)

order, _, err := client.Checkout.CreateOrderMinimal(ctx, selcom.CreateOrderMinimalRequest{
    Vendor: "VENDORTILL", OrderID: "ORD-1001",
    BuyerEmail: "john@example.com", BuyerName: "John", BuyerPhone: "255700000000",
    Amount: 5000, Currency: "TZS", NoOfItems: 1,
    OrderOptions: selcom.OrderOptions{WebhookURL: "https://shop.example/selcom/webhook"},
})
payURL, _ := order.GatewayURL()
```

See `example/main.go` for a full flow including the webhook handler.

## Layout

| File | Contents |
|---|---|
| `selcom/client.go` | `Client`, options, `Post` / `Get` / `Delete` / `Do`, retries |
| `selcom/signer.go` | Signing string, HS256 + RS256 signers, timestamp format |
| `selcom/fields.go` | Ordered `Fields` type, value formatting for signing |
| `selcom/response.go` | Response envelope, `FlexString` |
| `selcom/errors.go` | `APIError`, `IsResultCode` |
| `selcom/checkout.go` | Checkout service: all 12 endpoints |
| `selcom/webhook.go` | `ParseWebhook`, `WebhookHandler` |
| `selcom/c2b.go` | C2B service: push USSD, status query, `C2BHandler` for inbound calls |
| `selcom/tests/` | Tests, run against the public API only |

## Generic calls

`Post`, `Get` and `Delete` sign and send any endpoint that has no typed
method yet:

```go
resp, err := client.Post(ctx, "/v1/vendor/balance", selcom.Fields{}.Add("vendor", "VENDORTILL"))
```

## Behaviour

- **Signatures are checked against known-good vectors** in
  `selcom/tests/testdata/golden.json` (`go test ./...`).
- **Errors.** Network failures, non-JSON replies, HTTP errors and any
  `resultcode` other than `000` (success) or `111`/`927` (in progress) return
  an error. `*APIError` carries the result code, message and full response.
  `999` means the outcome is unknown, not failed: `selcom.IsAmbiguous(err)`
  detects it. Don't resend the payment; query its status again in a few
  minutes.
- **Retries.** GET only (default 2, with doubling backoff) on network errors
  and HTTP 502/503/504. POST and DELETE are never retried, so a payment
  request is never sent twice.
- **Signing.** HS256 by default; `WithSigner(selcom.RSASigner{Key: k})` for
  RS256. Every attempt is signed with a fresh timestamp.
- **URLs** in Checkout requests (redirect, cancel, webhook) are Base64-encoded
  automatically; `OrderCreated.GatewayURL()` decodes the payment page URL.
- **Nested values are refused.** Selcom signs flat fields only; use keys like
  `billing.firstname`.

## Webhooks

`WebhookHandler` verifies the `Digest` header with your API secret, requires
`transid`, `order_id` and `payment_status` to be among the signed fields, then
calls your function. Selcom does not document exactly how it signs webhooks;
the check assumes the same HS256 scheme as API requests. **Test with a real
Selcom callback first.** If genuine callbacks are rejected, pass
`selcom.SkipSignatureCheck()` and always confirm with
`Checkout.OrderStatus` before fulfilling (the example does this anyway).

## C2B

Ask a customer's wallet to pay, then wait for Selcom's notification:

```go
resp, err := client.C2B.PushUSSD(ctx, selcom.PushUSSDRequest{
    TransID: "T-1001", UtilityRef: "AB12345", Amount: 1000,
    Vendor: "VENDORTILL", MSISDN: "255700000000",
})
```

Success here only means the prompt reached the wallet. The payment is
confirmed by the notification below, or by `client.C2B.QueryStatus(ctx,
transID, reference)` if none arrives.

Selcom also calls your system during each C2B payment. Serve those calls with
`C2BHandler`; it routes on the last path segment (`/lookup`, `/validation`,
`/notification`), so mount it under any prefix:

```go
http.Handle("/selcom/c2b/", &selcom.C2BHandler{
    Token: os.Getenv("SELCOM_C2B_TOKEN"), // the Bearer token you agree with Selcom
    Lookup: func(ctx context.Context, r *selcom.C2BRequest) (selcom.C2BAnswer, error) {
        acct, ok := accounts[r.UtilityRef]
        if !ok {
            return selcom.C2BReject(selcom.C2BInvalidReference, "unknown account"), nil
        }
        return selcom.C2BAccept(acct.Name), nil
    },
    Validate: func(ctx context.Context, r *selcom.C2BRequest) (selcom.C2BAnswer, error) {
        if n, err := r.Amount.Int64(); err != nil || n < 500 {
            return selcom.C2BReject(selcom.C2BAmountTooLow, "minimum is 500"), nil
        }
        return selcom.C2BAccept(""), nil
    },
    Notify: func(ctx context.Context, r *selcom.C2BRequest) error {
        return recordPayment(ctx, r.TransID, r.UtilityRef, r.Amount) // idempotent on TransID
    },
})
```

### Vendor and operators

`Vendor` is your own Selcom till or float account number, issued by Selcom
when your merchant account is set up (the docs use `VENDORTILL` as a
placeholder). Use the sandbox value Selcom gives you for testing.

`C2BRequest.Operator` names the wallet the customer paid from:

| Constant | Value | Wallet |
|---|---|---|
| `OperatorAirtelMoney` | `AIRTELMONEY` | Airtel Money |
| `OperatorMPesa` | `MPESA-TZ` | Vodacom M-Pesa |
| `OperatorTigoPesa` | `TIGOPESATZ` | Tigo Pesa (Mixx by Yas) |
| `OperatorHaloPesa` | `HALOPESATZ` | Halotel HaloPesa |
| `OperatorTTCLMobile` | `TTCLMOBILE` | TTCL T-Pesa |
| `OperatorZantelEzyPesa` | `ZANTELEZPESA` | Zantel Ezy Pesa |

These are the values in Selcom's docs; Selcom may send others, so don't
reject an unknown operator.

### Notes

- A rejected or failed **validation** makes Selcom reverse the payment.
- A failed or slow **notification** does not: Selcom holds the payment for
  manual reconciliation. Keep `Notify` fast and idempotent.
- An error from your function is answered with HTTP 500 and resultcode `400`.
  A nil function leaves its endpoint answering 404.
- These calls carry a Bearer token only, no signature. Serve them over HTTPS
  and keep the token secret.
- Selcom's docs give no sample bodies for these calls. The field names follow
  the documented tables; **test with real Selcom traffic before going live.**

## Status

| Service | Status |
|---|---|
| Core client, signing, errors, retries, RS256 | Done |
| Checkout (12 endpoints) + webhook | Done |
| Utility payments | To do |
| Wallet cash-in | To do |
| Selcom Pesa | To do |
| Agent / POS cash-out | To do |
| Float account balance | To do |
| C2B (push USSD, query, inbound lookup/validation/notification) | Done |
| Qwiksend (bank transfer) | To do |
| VCN (virtual cards) | To do |
| IMT (international transfers) | To do |

Not yet tested against Selcom's live or sandbox gateway.
