# selcom-go

Go client for the Selcom API Gateway. A port of the PHP package
`selcom/selcom-apigw-client`, extended with typed services, error handling,
RS256 signing and webhook verification.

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
| `selcom/fields.go` | Ordered `Fields` type, PHP-compatible value formatting |
| `selcom/response.go` | Response envelope, `FlexString` |
| `selcom/errors.go` | `APIError`, `IsResultCode` |
| `selcom/checkout.go` | Checkout service: all 12 endpoints |
| `selcom/webhook.go` | `ParseWebhook`, `WebhookHandler` |
| `tools/gen_golden.php` | Produces `selcom/testdata/golden.json` with the original PHP client |

## Mapping from the PHP package

| PHP | Go |
|---|---|
| `new Client($url, $key, $secret)` | `selcom.New(url, key, secret, opts...)` |
| `computeHeader($data)` | `selcom.ComputeHeaders(key, signer, ts, fields)` |
| `postFunc($path, $data)` | `client.Post(ctx, path, fields)` |
| `getFunc($path, $data)` | `client.Get(ctx, path, fields)` |
| `deleteFunc($path, $data)` | `client.Delete(ctx, path, fields)` |

Generic calls still work for any endpoint not wrapped yet:

```go
resp, err := client.Post(ctx, "/v1/vendor/balance", selcom.Fields{}.Add("vendor", "VENDORTILL"))
```

## Behaviour

- **Signatures match the PHP client byte for byte.** Tests compare against
  digests produced by running the original PHP code (`go test ./...`).
- **Errors.** Network failures, non-JSON replies, HTTP errors and any
  `resultcode` other than `000` (success) or `111` (in progress) return an
  error. `*APIError` carries the result code, message and full response.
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
| C2B (push USSD, query, inbound lookup/validation/notification) | To do |
| Qwiksend (bank transfer) | To do |
| VCN (virtual cards) | To do |
| IMT (international transfers) | To do |

Not yet tested against Selcom's live or sandbox gateway.
