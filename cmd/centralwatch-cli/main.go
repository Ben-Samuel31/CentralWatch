// centralwatch-cli runs saved CentralWatch scenarios in CI or a terminal.
package main

import (
	"CentralWatch/internal/app"
	"CentralWatch/internal/ci"
	"CentralWatch/internal/domain"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
)

type secretFlags []string

func (items *secretFlags) String() string         { return strings.Join(*items, ",") }
func (items *secretFlags) Set(value string) error { *items = append(*items, value); return nil }

func main() {
	workspace := flag.String("workspace", "", "Path to the CentralWatch SQLite workspace")
	environmentSelector := flag.String("environment", "", "Environment ID or name (required)")
	scenarioSelector := flag.String("scenarios", "", "Comma-separated scenario IDs or names; defaults to all enabled scenarios for the environment service")
	serviceSelector := flag.String("service", "", "Optional service ID or name; runs its enabled scenarios")
	chain := flag.Bool("chain", false, "Share captured values across selected scenarios")
	jsonPath := flag.String("json", "centralwatch-report.json", "JSON report path; use - to write to stdout")
	junitPath := flag.String("junit", "", "Optional JUnit XML report path")
	var runtimeSecrets secretFlags
	flag.Var(&runtimeSecrets, "secret", "Runtime credential as environment:...:auth=value; repeat as needed")
	flag.Parse()
	if strings.TrimSpace(*environmentSelector) == "" {
		fail("--environment is required")
	}

	application, err := app.New(*workspace)
	if err != nil {
		fail("open workspace: %v", err)
	}
	defer application.Shutdown(nil)
	for _, item := range runtimeSecrets {
		parts := strings.SplitN(item, "=", 2)
		if len(parts) != 2 {
			fail("--secret must use reference=value")
		}
		if err := application.SetRuntimeSecret(parts[0], parts[1]); err != nil {
			fail("set runtime secret: %v", err)
		}
	}
	dashboard, err := application.GetDashboard()
	if err != nil {
		fail("read workspace: %v", err)
	}
	environment, ok := findEnvironment(dashboard.Environments, *environmentSelector)
	if !ok {
		fail("environment %q was not found", *environmentSelector)
	}
	if strings.TrimSpace(*serviceSelector) != "" {
		service, found := findService(dashboard.Services, *serviceSelector)
		if !found || service.ID != environment.ServiceID {
			fail("service %q does not match environment %q", *serviceSelector, environment.Name)
		}
	}
	ids, err := selectScenarios(dashboard.Scenarios, environment.ServiceID, *scenarioSelector)
	if err != nil {
		fail("select scenarios: %v", err)
	}
	var runs []domain.RunSummary
	if *chain {
		runs, err = application.RunScenarioChain(ids, environment.ID)
	} else {
		runs, err = application.RunScenarios(ids, environment.ID)
	}
	if err != nil {
		fail("run scenarios: %v", err)
	}
	report := ci.NewReport(environment.Name, runs)
	jsonOutput, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		fail("write JSON report: %v", err)
	}
	if *jsonPath == "-" {
		fmt.Println(string(jsonOutput))
	} else if err := os.WriteFile(*jsonPath, jsonOutput, 0o600); err != nil {
		fail("write JSON report: %v", err)
	}
	if *junitPath != "" {
		output, err := report.JUnit()
		if err != nil {
			fail("render JUnit report: %v", err)
		}
		if err := os.WriteFile(*junitPath, output, 0o600); err != nil {
			fail("write JUnit report: %v", err)
		}
	}
	fmt.Printf("CentralWatch: %d passed, %d failed, %d cancelled (%s)\n", report.Passed, report.Failed, report.Cancelled, environment.Name)
	if !report.Successful() {
		os.Exit(1)
	}
}

func findEnvironment(items []domain.Environment, selector string) (domain.Environment, bool) {
	for _, item := range items {
		if item.ID == selector || strings.EqualFold(item.Name, selector) {
			return item, true
		}
	}
	return domain.Environment{}, false
}
func findService(items []domain.Service, selector string) (domain.Service, bool) {
	for _, item := range items {
		if item.ID == selector || strings.EqualFold(item.Name, selector) {
			return item, true
		}
	}
	return domain.Service{}, false
}

func selectScenarios(items []domain.Scenario, serviceID, scenarioSelector string) ([]string, error) {
	wanted := map[string]bool{}
	for _, value := range strings.Split(scenarioSelector, ",") {
		if value = strings.TrimSpace(value); value != "" {
			wanted[value] = true
		}
	}
	ids := []string{}
	for _, item := range items {
		if item.ServiceID != serviceID || !item.Enabled {
			continue
		}
		if len(wanted) == 0 {
			ids = append(ids, item.ID)
			continue
		}
		for selector := range wanted {
			if selector == item.ID || strings.EqualFold(selector, item.Name) {
				ids = append(ids, item.ID)
				delete(wanted, selector)
				break
			}
		}
	}
	if len(wanted) > 0 {
		names := []string{}
		for name := range wanted {
			names = append(names, name)
		}
		return nil, fmt.Errorf("scenario not found or disabled: %s", strings.Join(names, ", "))
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("no enabled scenarios were selected")
	}
	return ids, nil
}
func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "centralwatch-cli: "+format+"\n", args...)
	os.Exit(2)
}
