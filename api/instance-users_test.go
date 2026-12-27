package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAPIUsers(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()

	apiTestRunningState = true

	server := NewServer()

	// 1. Create a user
	body := CreateUserRequest{
		Email:        "test@example.com",
		Firstname:    "fn",
		Lastname:     "ln",
		Type:         "Person",
		Abbreviation: "ab",
		Password:     "password",
	}
	bBytes, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", "/api/instances/testinst/users", bytes.NewReader(bBytes))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Errorf("Expected status 201 Created, got %d. Body: %s", rec.Code, rec.Body.String())
	}

	// 2. Get user details
	req = httptest.NewRequest("GET", "/api/instances/testinst/users/test@example.com", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}

	// 3. Update user details
	upBody := UpdateUserRequest{
		Firstname: "newfn",
	}
	upBytes, _ := json.Marshal(upBody)
	req = httptest.NewRequest("PUT", "/api/instances/testinst/users/test@example.com", bytes.NewReader(upBytes))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}

	// 4. Delete user
	req = httptest.NewRequest("DELETE", "/api/instances/testinst/users/test@example.com", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}
}
