// Package ci renders CentralWatch run summaries for CI systems.
package ci

import (
	"encoding/xml"
	"time"

	"CentralWatch/internal/domain"
)

type Report struct {
	GeneratedAt string              `json:"generatedAt"`
	Environment string              `json:"environment"`
	Runs        []domain.RunSummary `json:"runs"`
	Passed      int                 `json:"passed"`
	Failed      int                 `json:"failed"`
	Cancelled   int                 `json:"cancelled"`
}

func NewReport(environment string, runs []domain.RunSummary) Report {
	report := Report{GeneratedAt: time.Now().UTC().Format(time.RFC3339), Environment: environment, Runs: runs}
	for _, run := range runs {
		switch run.Status {
		case domain.RunPassed:
			report.Passed++
		case domain.RunCancelled:
			report.Cancelled++
		default:
			report.Failed++
		}
	}
	return report
}

func (r Report) Successful() bool { return r.Failed == 0 && r.Cancelled == 0 }

type junitSuite struct {
	XMLName  xml.Name        `xml:"testsuite"`
	Name     string          `xml:"name,attr"`
	Tests    int             `xml:"tests,attr"`
	Failures int             `xml:"failures,attr"`
	Errors   int             `xml:"errors,attr"`
	Time     float64         `xml:"time,attr"`
	Cases    []junitTestCase `xml:"testcase"`
}
type junitTestCase struct {
	Name    string        `xml:"name,attr"`
	Class   string        `xml:"classname,attr"`
	Time    float64       `xml:"time,attr"`
	Failure *junitFailure `xml:"failure,omitempty"`
}
type junitFailure struct {
	Message string `xml:"message,attr"`
	Body    string `xml:",chardata"`
}

func (r Report) JUnit() ([]byte, error) {
	suite := junitSuite{Name: "CentralWatch", Tests: len(r.Runs), Failures: r.Failed, Errors: r.Cancelled}
	for _, run := range r.Runs {
		item := junitTestCase{Name: run.ScenarioName, Class: r.Environment, Time: float64(run.DurationMS) / 1000}
		suite.Time += item.Time
		if run.Status != domain.RunPassed {
			message := run.Explanation
			if message == "" {
				message = string(run.Status)
			}
			item.Failure = &junitFailure{Message: message, Body: message}
		}
		suite.Cases = append(suite.Cases, item)
	}
	return xml.MarshalIndent(suite, "", "  ")
}
