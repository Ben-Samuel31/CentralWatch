package main

import (
	"CentralWatch/db"
	"CentralWatch/models"
	"CentralWatch/tester"
	"embed"
	"errors"
	"io/fs"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
)

//go:embed all:frontend
var frontendAssets embed.FS

func main() {
	db.InitDB()
	server := gin.Default()

	// Get the sub-filesystem for the frontend directory
	fSys, err := fs.Sub(frontendAssets, "frontend")
	if err != nil {
		panic(err)
	}

	server.GET("/events", getEvents)
	server.POST("/events", createEvent)

	server.GET("/tests", getTests)
	server.POST("/tests", createTest)
	server.DELETE("/tests/:id", deleteTest)
	server.POST("/tests/run", runTests)

	// Serve static files from embedded FS
	server.StaticFS("/", http.FS(fSys))

	server.Run(":8080")
}

func getTests(context *gin.Context) {
	tests, err := models.GetAllTestCases()
	if err != nil {
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Could not fetch tests"})
		return
	}
	context.JSON(http.StatusOK, tests)
}

func createTest(context *gin.Context) {
	var tc models.TestCase
	err := context.ShouldBindJSON(&tc)
	if err != nil {
		context.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	err = tc.Save()
	if err != nil {
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Could not save test"})
		return
	}
	context.JSON(http.StatusCreated, tc)
}

func deleteTest(context *gin.Context) {
	id, err := strconv.ParseInt(context.Param("id"), 10, 64)
	if err != nil {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Invalid test ID"})
		return
	}

	err = models.DeleteTestCase(id)
	if errors.Is(err, models.ErrTestCaseNotFound) {
		context.JSON(http.StatusNotFound, gin.H{"error": "Test not found"})
		return
	}
	if err != nil {
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Could not delete test"})
		return
	}
	context.JSON(http.StatusOK, gin.H{"message": "Test deleted"})
}

func runTests(context *gin.Context) {
	var req struct {
		TestIDs []int64 `json:"test_ids"`
	}
	if err := context.ShouldBindJSON(&req); err != nil {
		context.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	allTests, err := models.GetAllTestCases()
	if err != nil {
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Could not fetch tests"})
		return
	}

	var testsToRun []tester.TestCase
	idMap := make(map[int64]bool)
	for _, id := range req.TestIDs {
		idMap[id] = true
	}

	for _, t := range allTests {
		if len(req.TestIDs) == 0 || idMap[t.ID] {
			testsToRun = append(testsToRun, tester.TestCase{
				ID:             t.ID,
				Name:           t.Name,
				Method:         t.Method,
				URL:            t.URL,
				Headers:        t.Headers,
				Body:           t.Body,
				ExpectedStatus: t.ExpectedStatus,
				ExpectedBody:   t.ExpectedBody,
				Description:    t.Description,
			})
		}
	}

	results := tester.RunTests(testsToRun)
	context.JSON(http.StatusOK, results)
}

func getEvents(context *gin.Context) {
	events, err := models.GetAllEvents()
	if err != nil {
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Could not fetch events"})
		return
	}
	context.JSON(http.StatusOK, events)
}

func createEvent(context *gin.Context) {
	var event models.Event
	err := context.ShouldBindJSON(&event)
	if err != nil {
		context.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})
		return
	}

	err = event.Save()
	if err != nil {
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Could not save event"})
		return
	}

	context.JSON(http.StatusCreated, gin.H{
		"event": event,
	})
}
