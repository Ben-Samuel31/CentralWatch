package models

import (
	"CentralWatch/db"
	"encoding/json"
	"errors"
	"time"
)

var ErrTestCaseNotFound = errors.New("test case not found")

type Event struct {
	ID          int64     `json:"id"`
	Title       string    `json:"title" binding:"required"`
	Description string    `json:"description" binding:"required"`
	Date        time.Time `json:"date" binding:"required"`
}

func (e *Event) Save() error {
	query := `INSERT INTO events (name, description, dateTime) VALUES ($1, $2, $3) RETURNING id`
	err := db.DB.QueryRow(query, e.Title, e.Description, e.Date).Scan(&e.ID)
	return err
}

func GetAllEvents() ([]Event, error) {
	query := "SELECT id, name, description, dateTime FROM events"
	rows, err := db.DB.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var events []Event
	for rows.Next() {
		var event Event
		err := rows.Scan(&event.ID, &event.Title, &event.Description, &event.Date)
		if err != nil {
			return nil, err
		}
		events = append(events, event)
	}

	return events, rows.Err()
}

type TestCase struct {
	ID             int64             `json:"id"`
	Name           string            `json:"name" binding:"required"`
	Method         string            `json:"method" binding:"required"`
	URL            string            `json:"url" binding:"required"`
	Headers        map[string]string `json:"headers"`
	Body           any               `json:"body"`
	ExpectedStatus int               `json:"expected_status"`
	ExpectedBody   map[string]any    `json:"expected_body"`
	Description    string            `json:"description"`
}

func (tc *TestCase) Save() error {
	headersJSON, err := json.Marshal(tc.Headers)
	if err != nil {
		return err
	}
	bodyJSON, err := json.Marshal(tc.Body)
	if err != nil {
		return err
	}
	expectedBodyJSON, err := json.Marshal(tc.ExpectedBody)
	if err != nil {
		return err
	}

	query := `INSERT INTO test_cases (name, method, url, headers, body, expected_status, expected_body, description) 
	          VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id`

	err = db.DB.QueryRow(query, tc.Name, tc.Method, tc.URL, string(headersJSON), string(bodyJSON), tc.ExpectedStatus, string(expectedBodyJSON), tc.Description).Scan(&tc.ID)
	return err
}

func GetAllTestCases() ([]TestCase, error) {
	query := `SELECT id, name, method, url,
		COALESCE(headers, '{}'), COALESCE(body, 'null'), COALESCE(expected_status, 0),
		COALESCE(expected_body, 'null'), COALESCE(description, '')
		FROM test_cases ORDER BY id`
	rows, err := db.DB.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var tests []TestCase
	for rows.Next() {
		var tc TestCase
		var headers, body, expectedBody string
		err := rows.Scan(&tc.ID, &tc.Name, &tc.Method, &tc.URL, &headers, &body, &tc.ExpectedStatus, &expectedBody, &tc.Description)
		if err != nil {
			return nil, err
		}

		if err := json.Unmarshal([]byte(headers), &tc.Headers); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(body), &tc.Body); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(expectedBody), &tc.ExpectedBody); err != nil {
			return nil, err
		}

		tests = append(tests, tc)
	}

	return tests, rows.Err()
}

func DeleteTestCase(id int64) error {
	query := "DELETE FROM test_cases WHERE id = $1"
	result, err := db.DB.Exec(query, id)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return ErrTestCaseNotFound
	}
	return nil
}
