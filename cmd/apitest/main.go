package main

import (
	"CentralWatch/tester"
	"fmt"
	"net/url"
	"os"
)

func main() {
	baseURL := "http://localhost:8080"
	testFile := "tests.json"

	if len(os.Args) > 1 {
		testFile = os.Args[1]
	}
	if len(os.Args) > 2 {
		baseURL = os.Args[2]
	}

	fmt.Printf("Loading tests from %s...\n", testFile)
	tests, err := tester.LoadTestsFromFile(testFile)
	if err != nil {
		fmt.Printf("Failed to load tests: %v\n", err)
		os.Exit(1)
	}

	// Replace only the scheme and host so each test retains its configured path
	// and query string.
	if len(os.Args) > 2 {
		base, err := url.Parse(baseURL)
		if err != nil || base.Scheme == "" || base.Host == "" {
			fmt.Printf("Invalid base URL: %s\n", baseURL)
			os.Exit(1)
		}
		for i := range tests {
			target, err := url.Parse(tests[i].URL)
			if err != nil {
				fmt.Printf("Invalid URL in test %q: %v\n", tests[i].Name, err)
				os.Exit(1)
			}
			target.Scheme = base.Scheme
			target.Host = base.Host
			tests[i].URL = target.String()
		}
	}

	fmt.Printf("Starting API tests against %s...\n\n", baseURL)
	results := tester.RunTests(tests)

	passed := 0
	for _, r := range results {
		if r.Passed {
			passed++
		}
	}

	fmt.Printf("\nSummary: %d/%d tests passed\n", passed, len(tests))

	reportFile := "report.json"
	if err := tester.SaveResultsToFile(results, reportFile); err != nil {
		fmt.Printf("Failed to save report: %v\n", err)
	} else {
		fmt.Printf("Report saved to %s\n", reportFile)
	}

	if passed < len(tests) {
		os.Exit(1)
	}
}
