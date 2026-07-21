package main

import (
	"testing"

	"CentralWatch/internal/domain"
)

func TestSelectScenariosUsesEnabledScenariosAndFriendlyNames(t *testing.T) {
	items := []domain.Scenario{{ID: "health", Name: "Health", ServiceID: "svc", Enabled: true}, {ID: "checkout", Name: "Checkout", ServiceID: "svc", Enabled: true}, {ID: "disabled", Name: "Disabled", ServiceID: "svc", Enabled: false}, {ID: "other", Name: "Other", ServiceID: "other", Enabled: true}}
	ids, err := selectScenarios(items, "svc", "health, checkout")
	if err != nil || len(ids) != 2 || ids[0] != "health" || ids[1] != "checkout" {
		t.Fatalf("unexpected selection: %#v (%v)", ids, err)
	}
	ids, err = selectScenarios(items, "svc", "")
	if err != nil || len(ids) != 2 {
		t.Fatalf("expected all enabled scenarios: %#v (%v)", ids, err)
	}
	if _, err = selectScenarios(items, "svc", "Disabled"); err == nil {
		t.Fatal("disabled scenario should be rejected")
	}
}
