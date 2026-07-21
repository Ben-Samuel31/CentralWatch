package ci

import (
	"strings"
	"testing"

	"CentralWatch/internal/domain"
)

func TestReportCountsAndRendersJUnit(t *testing.T) {
	report := NewReport("Staging", []domain.RunSummary{{ScenarioName: "Health", Status: domain.RunPassed, DurationMS: 120}, {ScenarioName: "Checkout", Status: domain.RunFailed, DurationMS: 300, Explanation: "Expected 201"}})
	if report.Successful() || report.Passed != 1 || report.Failed != 1 {
		t.Fatalf("unexpected report: %#v", report)
	}
	output, err := report.JUnit()
	if err != nil || !strings.Contains(string(output), `tests="2"`) || !strings.Contains(string(output), "Expected 201") {
		t.Fatalf("unexpected JUnit: %s (%v)", output, err)
	}
}
