// Package plans holds the fixed Plans a Deployment can be sized with.
// Prices are for display only: no money moves. To add a Plan, add it to all.
package plans

// Plan is a named, fixed-price size tier.
type Plan struct {
	ID            string
	Name          string
	CPUs          float64
	MemoryMB      int
	PriceEURCents int // per month
}

var all = []Plan{
	{ID: "mini", Name: "Mini", CPUs: 0.5, MemoryMB: 256, PriceEURCents: 500},
	{ID: "standard", Name: "Standard", CPUs: 1, MemoryMB: 512, PriceEURCents: 1000},
	{ID: "pro", Name: "Pro", CPUs: 2, MemoryMB: 1024, PriceEURCents: 2000},
}

// All returns every Plan, cheapest first.
func All() []Plan {
	return append([]Plan(nil), all...)
}

// ByID finds a Plan by its id.
func ByID(id string) (Plan, bool) {
	for _, p := range all {
		if p.ID == id {
			return p, true
		}
	}
	return Plan{}, false
}
