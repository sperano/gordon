package submit

import "testing"

func TestHoldMessage(t *testing.T) {
	cases := map[string]Hold{
		"variant claude-sonnet runs 2 of 2": {Reason: HoldLimit, Variant: "claude-sonnet", Running: 2, Limit: 2},
		"branch kelos/x held by y":          {Reason: HoldBranch, Branch: "kelos/x", Holder: "y"},
		"task answered first by y":          {Reason: HoldTask, Holder: "y"},
		"variant claude-sonnet on account primary runs 2 of 2": {Reason: HoldLimit, Variant: "claude-sonnet",
			Account: "primary", Running: 2, Limit: 2},
	}
	for want, h := range cases {
		if got := h.Message(); got != want {
			t.Fatalf("message %q, want %q", got, want)
		}
	}
}
