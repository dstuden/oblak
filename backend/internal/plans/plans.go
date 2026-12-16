// Package plans holds the fixed Plans that Deployments and Docker hosts are
// sized with. Prices are for display only: no money moves. To add a Plan, add
// it to all (Deployments) or hostPlans (Docker hosts).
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

// HostPlan is a named, fixed-price size for a Docker host: the size of its VM
// (ADR-0006). A separate list from the Deployment Plans until Deployments run
// on Docker hosts.
type HostPlan struct {
	ID            string
	Name          string
	Cores         int
	MemoryMB      int
	DiskGB        int
	PriceEURCents int // per month
}

var hostPlans = []HostPlan{
	{ID: "host-s", Name: "S", Cores: 1, MemoryMB: 1024, DiskGB: 20, PriceEURCents: 600},
	{ID: "host-m", Name: "M", Cores: 2, MemoryMB: 2048, DiskGB: 40, PriceEURCents: 1200},
	{ID: "host-l", Name: "L", Cores: 4, MemoryMB: 4096, DiskGB: 80, PriceEURCents: 2400},
}

// HostPlans returns every host Plan, cheapest first.
func HostPlans() []HostPlan {
	return append([]HostPlan(nil), hostPlans...)
}

// HostPlanByID finds a host Plan by its id.
func HostPlanByID(id string) (HostPlan, bool) {
	for _, p := range hostPlans {
		if p.ID == id {
			return p, true
		}
	}
	return HostPlan{}, false
}
