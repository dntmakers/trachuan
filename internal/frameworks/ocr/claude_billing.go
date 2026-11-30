package ocr

import (
	"errors"
	"net/http"
)

var errClaudeBillingRefusal = errors.New("claude billing refusal")

func claudeBillingRefusal(status int, data []byte) bool {
	if status != http.StatusBadRequest {
		return false
	}
	tree, err := parseProviderJSON(data, countProvider)
	if err != nil || tree == nil || !tree.valid {
		return false
	}
	e, err := tree.field("error")
	if err != nil || e == nil {
		return false
	}
	typ, err := openaiString(e, "type")
	if err != nil || typ != "invalid_request_error" {
		return false
	}
	message, err := openaiString(e, "message")
	return err == nil && message == "Your credit balance is too low to access the Anthropic API. Please go to Plans & Billing to upgrade or purchase credits."
}
