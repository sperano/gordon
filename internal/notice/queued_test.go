package notice

import (
	"errors"
	"testing"
)

func TestHoldRoundTrip(t *testing.T) {
	for _, h := range []Hold{
		{Run: "vikunja-7-gordon-sonnet", Reason: HoldLimit, Variant: "claude-sonnet", Running: 2, Limit: 2},
		{Run: "vikunja-7-gordon-sonnet", Reason: HoldLimit, Variant: "claude-sonnet", Account: "primary", Running: 2, Limit: 2},
		{Run: "vikunja-fu-gordon-7-c9", Reason: HoldBranch, Branch: "kelos/vikunja-7", Holder: "vikunja-7-gordon-opus"},
		{Run: "vik-7-gordon-followup-cmt9", Reason: HoldTask, Holder: "vik-7-gordon-impl-opus"},
		{Run: "vik-7-gordon-followup-cmt9", Reason: HoldTask, Holder: "vik-7-gordon-impl-opus", Retractable: true},
	} {
		got, err := ParseHold(h.Detail())
		if err != nil || got != h {
			t.Fatalf("ParseHold(%q) = %+v, %v; want %+v", h.Detail(), got, err, h)
		}
	}
}

func TestHoldKeyLeavesTheCountOut(t *testing.T) {
	a := Hold{Run: "r", Reason: HoldLimit, Variant: "claude-sonnet", Running: 2, Limit: 2}
	b := a
	b.Running = 3
	if a.Key() != "r:limit:claude-sonnet:2" || b.Key() != a.Key() {
		t.Fatalf("keys %q %q", a.Key(), b.Key())
	}
	if a.Detail() != "r:limit:claude-sonnet:2:2" || b.Detail() != "r:limit:claude-sonnet:2:3" {
		t.Fatalf("details %q %q", a.Detail(), b.Detail())
	}
	acct := Hold{Run: "r", Reason: HoldLimit, Variant: "claude-sonnet", Account: "primary", Running: 1, Limit: 2}
	if acct.Key() != "r:limit:claude-sonnet:2" || acct.Detail() != "r:limit:claude-sonnet:2:1:primary" {
		t.Fatalf("account key %q detail %q", acct.Key(), acct.Detail())
	}
	br := Hold{Run: "r", Reason: HoldBranch, Branch: "kelos/x", Holder: "y"}
	if br.Key() != "r:branch:kelos/x:y" || br.Detail() != br.Key() {
		t.Fatalf("branch key %q detail %q", br.Key(), br.Detail())
	}
}

func TestTaskHoldKeyLeavesTheHolderOut(t *testing.T) {
	a := Hold{Run: "r", Reason: HoldTask, Holder: "x"}
	b := a
	b.Holder = "y"
	if a.Key() != "r:task" || b.Key() != a.Key() {
		t.Fatalf("keys %q %q", a.Key(), b.Key())
	}
	if a.Detail() != "r:task:x" || b.Detail() != "r:task:y" {
		t.Fatalf("details %q %q", a.Detail(), b.Detail())
	}
	c := a
	c.Retractable = true
	if c.Key() != a.Key() || c.Detail() != "r:task:x:retract" {
		t.Fatalf("retractable key %q detail %q", c.Key(), c.Detail())
	}
}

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

func TestParseHoldRefusals(t *testing.T) {
	for _, d := range []string{"", "r", ":limit:v:2:2", "r:limit:v:2", "r:limit::2:2", "r:limit:v:x:2",
		"r:limit:v:2:x", "r:branch:b", "r:branch::y", "r:branch:b:", "r:other:a:b", "r:branch:b:y:z",
		"r:task", "r:task:", "r:task:y:z", ":task:y", "r:task::retract", "r:task:y:retract:z", "r:limit:v", "r:other:y",
		"r:limit:v:2:2:", "r:limit:v:2:2:a:b", "r:branch:b:y:z:w"} {
		if _, err := ParseHold(d); !errors.Is(err, ErrHold) {
			t.Fatalf("ParseHold(%q) = %v, want ErrHold", d, err)
		}
	}
}

func TestQueuedText(t *testing.T) {
	limit := QueuedText("/gordon", Hold{Run: "vikunja-7-gordon-sonnet", Reason: HoldLimit, Variant: "claude-sonnet", Running: 2, Limit: 2})
	want := "HOLD YOUR HORSES. KELOS TASK `vikunja-7-gordon-sonnet` WAITS IN LINE: " +
		"`claude-sonnet` ALREADY RUNS 2 OF ITS 2. IT STARTS BY ITSELF ONCE THAT CLEARS."
	if limit != want {
		t.Fatalf("limit text\n%s\nwant\n%s", limit, want)
	}
	limit = QueuedText("/gordon", Hold{Run: "vikunja-7-gordon-sonnet", Reason: HoldLimit, Variant: "claude-sonnet",
		Account: "primary", Running: 2, Limit: 2})
	want = "HOLD YOUR HORSES. KELOS TASK `vikunja-7-gordon-sonnet` WAITS IN LINE: " +
		"`claude-sonnet` ON ACCOUNT `primary` ALREADY RUNS 2 OF ITS 2. IT STARTS BY ITSELF ONCE THAT CLEARS."
	if limit != want {
		t.Fatalf("account limit text\n%s\nwant\n%s", limit, want)
	}
	branch := QueuedText("/gordon", Hold{Run: "r", Reason: HoldBranch, Branch: "kelos/<x>", Holder: "y"})
	want = "HOLD YOUR HORSES. KELOS TASK `r` WAITS IN LINE: BRANCH `kelos/<x>` " +
		"IS HELD BY KELOS TASK `y`. IT STARTS BY ITSELF ONCE THAT CLEARS."
	if branch != want {
		t.Fatalf("branch text\n%s\nwant\n%s", branch, want)
	}
	agent := QueuedText("@bot", Hold{Run: "r", Reason: HoldTask, Holder: "y"})
	want = "HOLD YOUR HORSES. KELOS TASK `r` WAITS IN LINE: THIS TASK IS ANSWERED BY KELOS TASK " +
		"`y` FIRST. IT STARTS BY ITSELF ONCE THAT CLEARS."
	if agent != want {
		t.Fatalf("held agent run's text\n%s\nwant\n%s", agent, want)
	}
	task := QueuedText("@bot", Hold{Run: "r", Reason: HoldTask, Holder: "y<z>", Retractable: true})
	want = "HOLD YOUR HORSES. KELOS TASK `r` WAITS IN LINE: THIS TASK IS ANSWERED BY KELOS TASK " +
		"`y<z>` FIRST. IT STARTS BY ITSELF ONCE THAT CLEARS. `@bot retract` TAKES IT " +
		"BACK UNTIL THEN."
	if task != want {
		t.Fatalf("task text\n%s\nwant\n%s", task, want)
	}
}
