package core

import (
	"testing"
)

func TestElementInSlice(t *testing.T) {
	strSlice := []string{"apple", "banana", "cherry"}
	if index := ElementInSlice("banana", &strSlice); index != 1 {
		t.Errorf("Expected index 1, got %d", index)
	}
	if index := ElementInSlice("grape", &strSlice); index != -1 {
		t.Errorf("Expected index -1, got %d", index)
	}

	intSlice := []int{10, 20, 30}
	if index := ElementInSlice(30, &intSlice); index != 2 {
		t.Errorf("Expected index 2, got %d", index)
	}
}

func TestGetNewUniqueID(t *testing.T) {
	id1 := GetNewUniqueID()
	id2 := GetNewUniqueID()
	if len(id1) != 8 {
		t.Errorf("Expected length 8, got %d", len(id1))
	}
	if id1 == id2 {
		t.Errorf("Expected unique IDs, got identical: %s", id1)
	}
}

func TestGetNewPassword(t *testing.T) {
	pass1 := GetNewPassword()
	pass2 := GetNewPassword()
	if len(pass1) == 0 {
		t.Errorf("Expected non-empty password")
	}
	if pass1 == pass2 {
		t.Errorf("Expected unique passwords, got identical")
	}
}

func TestJoinKey(t *testing.T) {
	key := JoinKey("a", "b", "c")
	if key != "a.b.c" {
		t.Errorf("Expected a.b.c, got %s", key)
	}
}

func TestToBool(t *testing.T) {
	if !ToBool("true") {
		t.Errorf("Expected true for 'true'")
	}
	if !ToBool("TRUE") {
		t.Errorf("Expected true for 'TRUE'")
	}
	if ToBool("false") {
		t.Errorf("Expected false for 'false'")
	}
	if ToBool("FALSE") {
		t.Errorf("Expected false for 'FALSE'")
	}
}
