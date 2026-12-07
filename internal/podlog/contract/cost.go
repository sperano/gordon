package contract

// CostPath is the API path suffix of a run's RunCost, after its run path.
const CostPath = "/cost"

// MaxCostItems bounds each list of a RunCost: its categories, its
// assumptions and an estimate's notes.
const MaxCostItems = 32

// MaxCostURLBytes bounds RunCost.BreakdownURL.
const MaxCostURLBytes = 2048

// CostStatus says how much of an estimate is known.
type CostStatus string

// Cost statuses, as Sillage names them; see contract/README.md.
const (
	// CostComplete is an estimate of every request.
	CostComplete CostStatus = "complete"
	// CostPartial is a lower bound: some usage could not be priced or seen.
	CostPartial CostStatus = "partial"
	// CostUnknown is no estimate at all, never zero.
	CostUnknown CostStatus = "unknown"
	// CostNone is a run that used no model.
	CostNone CostStatus = "none"
)

// CostStatuses lists every CostStatus, in the schema's order.
var CostStatuses = []CostStatus{CostComplete, CostPartial, CostUnknown, CostNone}

// RunCost is GET /api/v1/runs/{cluster}/{namespace}/{taskUID}/cost: the
// estimated API-equivalent cost of a run and of its task to date, as
// Sillage reports it, at the providers' public list prices. It is not what
// was billed.
type RunCost struct {
	Schema string `json:"schema"`
	// Final is false while more usage of the run may still arrive.
	Final bool `json:"final"`
	// Run is this run's estimate, Sillage's run entry as it is: never a
	// sum of its attempts, models or threads.
	Run CostEstimate `json:"run"`
	// Categories split Run by token category.
	Categories []CostCategory `json:"categories"`
	// Total is the task's to date, over Runs runs.
	Total       CostEstimate     `json:"total"`
	Runs        int64            `json:"runs"`
	Prices      CostPrices       `json:"prices"`
	Assumptions []CostAssumption `json:"assumptions"`
	// BreakdownURL is Sillage's page of the task's cost, when the server
	// knows Sillage's public address.
	BreakdownURL string `json:"breakdownURL,omitempty"`
}

// CostEstimate is one estimate: its status, its amount in USD (absent when
// nothing was priced) and the notes that lower its coverage.
type CostEstimate struct {
	Status       CostStatus `json:"status"`
	EstimatedUSD string     `json:"estimatedUSD,omitempty"`
	Notes        []string   `json:"notes"`
}

// CostCategory is a run's usage of one token category.
type CostCategory struct {
	Category     string `json:"category"`
	Tokens       int64  `json:"tokens"`
	EstimatedUSD string `json:"estimatedUSD,omitempty"`
	// Unpriced: some of its tokens have no price.
	Unpriced bool `json:"unpriced,omitempty"`
}

// CostPrices names the price table the estimates come from.
type CostPrices struct {
	Version    string `json:"version"`
	VerifiedAt string `json:"verifiedAt"`
}

// CostAssumption is what the estimates leave out, by code.
type CostAssumption struct {
	Code string `json:"code"`
	Text string `json:"text"`
}
