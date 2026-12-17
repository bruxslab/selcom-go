package selcom

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path"
)

// C2BService wraps the C2B (customer to business) collection endpoints.
type C2BService struct{ c *Client }

// PushUSSDRequest asks a customer's mobile wallet to pay a business.
type PushUSSDRequest struct {
	TransID    string // your unique transaction id
	UtilityRef string // payment reference or account number being paid
	Amount     int64
	Vendor     string // float account identifier
	MSISDN     string // wallet number that receives the USSD prompt, e.g. 255700000000
}

// PushUSSD calls POST /v1/wallet/pushussd, which sends a USSD prompt to the
// customer's wallet.
//
// Success only means the wallet provider accepted the prompt, not that the
// customer paid. The payment is confirmed by Selcom's C2B notification (see
// C2BHandler), or by QueryStatus when no notification arrives.
func (s *C2BService) PushUSSD(ctx context.Context, r PushUSSDRequest) (*Response, error) {
	f := Fields{}.
		Add("transid", r.TransID).
		Add("utilityref", r.UtilityRef).
		Add("amount", r.Amount).
		Add("vendor", r.Vendor).
		Add("msisdn", r.MSISDN)
	return s.c.Post(ctx, "/v1/wallet/pushussd", f)
}

// QueryStatus calls GET /v1/c2b/query-status. Give the transid, the Selcom
// reference, or both. The outcome is in the response's ResultCode, and
// Message carries Selcom's description of the payment.
//
// A failed payment is returned as an *APIError. An unknown outcome (resultcode
// 999) is too; check it with IsAmbiguous and query again later rather than
// treating the payment as failed.
func (s *C2BService) QueryStatus(ctx context.Context, transID, reference string) (*Response, error) {
	if transID == "" && reference == "" {
		return nil, errors.New("selcom: transID or reference is required")
	}
	f := Fields{}.AddIf("transid", transID).AddIf("reference", reference)
	return s.c.Get(ctx, "/v1/c2b/query-status", f)
}

// Operators: the mobile wallets a C2B payment can come from, as sent in
// C2BRequest.Operator. Selcom may add others; treat unknown values as valid.
const (
	OperatorAirtelMoney   = "AIRTELMONEY"  // Airtel Money
	OperatorMPesa         = "MPESA-TZ"     // Vodacom M-Pesa
	OperatorTigoPesa      = "TIGOPESATZ"   // Tigo Pesa (Mixx by Yas)
	OperatorHaloPesa      = "HALOPESATZ"   // Halotel HaloPesa
	OperatorTTCLMobile    = "TTCLMOBILE"   // TTCL T-Pesa
	OperatorZantelEzyPesa = "ZANTELEZPESA" // Zantel Ezy Pesa
)

// Result codes a business returns to Selcom's C2B callbacks.
const (
	C2BInvalidReference = "010" // unknown account or utilityref
	C2BInvalidAmount    = "012"
	C2BAmountTooHigh    = "014"
	C2BAmountTooLow     = "015"
	C2BFailed           = "400" // any other failure on the business side
)

// C2BRequest is what Selcom sends to a business's lookup, validation and
// notification endpoints. Lookup requests carry no amount.
type C2BRequest struct {
	Operator   string     `json:"operator"` // one of the Operator* constants
	TransID    string     `json:"transid"`
	Reference  string     `json:"reference"` // Selcom's transaction reference
	UtilityRef string     `json:"utilityref"`
	Amount     FlexString `json:"amount"`
	MSISDN     string     `json:"msisdn"`

	// Raw is the request body as received.
	Raw []byte `json:"-"`
}

// C2BAnswer is a business's reply to a lookup or validation.
type C2BAnswer struct {
	ResultCode string // CodeSuccess, or one of the C2B* codes
	Message    string
	Name       string // optional: the account holder's name
	Amount     int64  // optional, lookup only: the amount due when it is fixed
}

// C2BAccept answers a lookup or validation with success.
func C2BAccept(name string) C2BAnswer {
	return C2BAnswer{ResultCode: CodeSuccess, Message: "Success", Name: name}
}

// C2BReject answers a lookup or validation with a failure code, such as
// C2BInvalidReference.
func C2BReject(code, message string) C2BAnswer {
	return C2BAnswer{ResultCode: code, Message: message}
}

// C2BHandler serves the endpoints Selcom calls during a C2B payment. It routes
// on the last path segment, so it can be mounted under any prefix:
//
//	/lookup        Lookup: does this utilityref exist, and what is owed?
//	/validation    Validate: may this payment go ahead? Funds have not moved.
//	/notification  Notify: the payment is complete.
//
// A nil function leaves its endpoint answering 404.
//
// Selcom authenticates these calls with "Authorization: Bearer <Token>", a
// token you agree with Selcom. They carry no signature.
//
// When Validate fails or times out, Selcom reverses the payment. When Notify
// fails or times out, the payment is not reversed: Selcom holds it for manual
// reconciliation, so make Notify fast and idempotent (key it on TransID).
type C2BHandler struct {
	Token    string
	Lookup   func(context.Context, *C2BRequest) (C2BAnswer, error)
	Validate func(context.Context, *C2BRequest) (C2BAnswer, error)
	Notify   func(context.Context, *C2BRequest) error
}

type c2bReply struct {
	Reference  string `json:"reference"`
	ResultCode string `json:"resultcode"`
	Result     string `json:"result"`
	Message    string `json:"message"`
	Name       string `json:"name,omitempty"`
	Amount     int64  `json:"amount,omitempty"`
}

func (h *C2BHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var (
		answer func(context.Context, *C2BRequest) (C2BAnswer, error)
		lookup bool
	)
	switch path.Base(r.URL.Path) {
	case "lookup":
		answer, lookup = h.Lookup, true
	case "validation":
		answer = h.Validate
	case "notification":
		if h.Notify != nil {
			answer = func(ctx context.Context, req *C2BRequest) (C2BAnswer, error) {
				if err := h.Notify(ctx, req); err != nil {
					return C2BAnswer{}, err
				}
				return C2BAccept(""), nil
			}
		}
	}
	if answer == nil {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !h.authorized(r) {
		writeC2B(w, http.StatusUnauthorized, c2bReply{ResultCode: C2BFailed, Message: "unauthorized"})
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	req := &C2BRequest{Raw: body}
	if err == nil {
		err = json.Unmarshal(body, req)
	}
	if err != nil {
		writeC2B(w, http.StatusBadRequest, c2bReply{ResultCode: C2BFailed, Message: "invalid request body"})
		return
	}

	a, err := answer(r.Context(), req)
	if err != nil {
		writeC2B(w, http.StatusInternalServerError, c2bReply{Reference: req.Reference, ResultCode: C2BFailed, Message: "processing error"})
		return
	}
	reply := c2bReply{Reference: req.Reference, ResultCode: a.ResultCode, Message: a.Message, Name: a.Name}
	if lookup {
		reply.Amount = a.Amount
	}
	if reply.ResultCode == "" {
		reply.ResultCode = CodeSuccess
	}
	writeC2B(w, http.StatusOK, reply)
}

func (h *C2BHandler) authorized(r *http.Request) bool {
	if h.Token == "" {
		return false
	}
	want := "Bearer " + h.Token
	return subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte(want)) == 1
}

func writeC2B(w http.ResponseWriter, status int, reply c2bReply) {
	reply.Result = "SUCCESS"
	if reply.ResultCode != CodeSuccess {
		reply.Result = "FAILED"
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(reply)
}
