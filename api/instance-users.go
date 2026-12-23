package api

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/Chemotion/chemOrc/engine"
	"github.com/gomarten/marten"
)

// CreateUserRequest body struct for user creation
type CreateUserRequest struct {
	Email        string `json:"email"`
	Firstname    string `json:"firstname"`
	Lastname     string `json:"lastname"`
	Type         string `json:"type"` // Admin or Person
	Abbreviation string `json:"abbreviation"`
	Password     string `json:"password"`
}

// UpdateUserRequest body struct for user update
type UpdateUserRequest struct {
	// NewEmail changes the user's e-mail address (the path names the user
	// by the address it has now).
	NewEmail     string `json:"newEmail"`
	Firstname    string `json:"firstname"`
	Lastname     string `json:"lastname"`
	Abbreviation string `json:"abbreviation"`
	Password     string `json:"password"`
}

func handleListUsers(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceUpValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	inactive := 0
	if v := c.Request.URL.Query().Get("inactive"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return c.BadRequest("inactive must be a number of days, 0 or more")
		}
		inactive = n
	}
	users, err := engine.ListUsers(name, inactive)
	if err != nil {
		return c.ServerError(err.Error())
	}
	if users == nil {
		users = []engine.UserStat{}
	}
	return c.OK(users)
}

func handleCreateUser(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceUpValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	var req CreateUserRequest
	if err := c.Bind(&req); err != nil {
		return c.BadRequest(err.Error())
	}
	if err := emailValidate(req.Email); err != nil {
		return c.BadRequest(fmt.Sprintf("email is invalid: %s", err.Error()))
	}
	if err := nameValidate(req.Firstname); err != nil {
		return c.BadRequest(fmt.Sprintf("firstname is invalid: %s", err.Error()))
	}
	if err := nameValidate(req.Lastname); err != nil {
		return c.BadRequest(fmt.Sprintf("lastname is invalid: %s", err.Error()))
	}
	if err := nameValidate(req.Abbreviation); err != nil {
		return c.BadRequest(fmt.Sprintf("abbreviation is invalid: %s", err.Error()))
	}
	if err := passwordValidate(req.Password); err != nil {
		return c.BadRequest(fmt.Sprintf("password is invalid: %s", err.Error()))
	}
	if req.Type == "" {
		req.Type = "Person"
	}
	if req.Type != "Person" && req.Type != "Admin" {
		return c.BadRequest("type must be Person or Admin")
	}

	taken, errLookup := engine.UserExists(name, req.Email)
	if errLookup != nil {
		return c.ServerError(errLookup.Error())
	}
	if taken {
		return c.BadRequest(fmt.Sprintf("A user with email %s already exists in instance %s.", req.Email, name))
	}

	if err := engine.CreateUser(name, req.Email, req.Firstname, req.Lastname, req.Type, req.Abbreviation, req.Password); err != nil {
		return c.ServerError(err.Error())
	}
	return c.Created(marten.M{
		"message": "User created successfully",
	})
}

// userKeyParam reads the user a path names: an email address or an
// abbreviation.
func userKeyParam(c *marten.Ctx) (string, error) {
	key := strings.TrimSpace(c.Param("user"))
	if err := engine.UserKeyValidate(key); err != nil {
		return "", err
	}
	return key, nil
}

// userLookupFailure answers a lookup that did not name exactly one user:
// 404 when none matches, 409 with the matches when several do.
func userLookupFailure(c *marten.Ctx, err error) error {
	var several *engine.AmbiguousUserError
	switch {
	case errors.Is(err, engine.ErrUserNotFound):
		return c.NotFound(err.Error())
	case errors.As(err, &several):
		return c.JSON(http.StatusConflict, marten.M{"error": err.Error(), "matches": several.Matches})
	}
	return c.ServerError(err.Error())
}

// findUserParam finds the user the path names, in the instance that is up.
// When handled is true the response is already written (err is its result).
func findUserParam(c *marten.Ctx) (name string, ref engine.UserRef, handled bool, err error) {
	name = c.Param("name")
	if err := instanceUpValidate(name); err != nil {
		return name, ref, true, c.BadRequest(err.Error())
	}
	key, err := userKeyParam(c)
	if err != nil {
		return name, ref, true, c.BadRequest(err.Error())
	}
	ref, err = engine.FindUser(name, key)
	if err != nil {
		return name, ref, true, userLookupFailure(c, err)
	}
	return name, ref, false, nil
}

func handleGetUserDetails(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceUpValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	key, err := userKeyParam(c)
	if err != nil {
		return c.BadRequest(err.Error())
	}
	details, err := engine.GetUserDetails(name, key)
	if err != nil {
		return userLookupFailure(c, err)
	}
	return c.OK(details)
}

func handleUpdateUser(c *marten.Ctx) error {
	name, ref, handled, err := findUserParam(c)
	if handled {
		return err
	}
	var req UpdateUserRequest
	if err := c.Bind(&req); err != nil {
		return c.BadRequest(err.Error())
	}
	req.NewEmail = strings.TrimSpace(req.NewEmail)
	if req.NewEmail == "" && req.Firstname == "" && req.Lastname == "" && req.Abbreviation == "" && req.Password == "" {
		return c.BadRequest("At least one detail to update must be specified (newEmail, firstname, lastname, abbreviation, password)")
	}

	// every field is checked before any is changed, and the changes go in
	// one update: all of them or none
	updates := map[string]any{}
	for _, f := range []struct {
		label, key, value string
		validate          func(string) error
	}{
		{"newEmail", "email", req.NewEmail, emailValidate},
		{"firstname", "first_name", req.Firstname, nameValidate},
		{"lastname", "last_name", req.Lastname, nameValidate},
		{"abbreviation", "name_abbreviation", req.Abbreviation, nameValidate},
		{"password", "password", req.Password, passwordValidate},
	} {
		if f.value == "" {
			continue
		}
		if err := f.validate(f.value); err != nil {
			return c.BadRequest(fmt.Sprintf("%s is invalid: %s", f.label, err.Error()))
		}
		updates[f.key] = f.value
	}
	if _, err := engine.UpdateUser(name, ref.Email, updates); err != nil {
		if errors.Is(err, engine.ErrUserRejected) {
			// the ELN's own checks said no: the request is at fault, and a
			// value that is already taken is a conflict
			if strings.Contains(err.Error(), "already been taken") {
				return c.JSON(http.StatusConflict, marten.M{"error": err.Error()})
			}
			return c.BadRequest(err.Error())
		}
		return c.ServerError(err.Error())
	}

	return c.OK(marten.M{
		"message": "User updated successfully",
	})
}

func handleUnlockUser(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceUpValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	key, err := userKeyParam(c)
	if err != nil {
		return c.BadRequest(err.Error())
	}
	if _, _, err := engine.UnlockUser(name, key); err != nil {
		return userLookupFailure(c, err)
	}
	return c.OK(marten.M{
		"message": "User unlocked successfully",
	})
}

func handleResetTwoFactor(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceUpValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	key, err := userKeyParam(c)
	if err != nil {
		return c.BadRequest(err.Error())
	}
	ref, wasOn, err := engine.ResetTwoFactor(name, key)
	if err != nil {
		return userLookupFailure(c, err)
	}
	return c.OK(marten.M{
		"message": engine.TwoFactorResetMessage(ref, wasOn),
	})
}

func handleDeleteUser(c *marten.Ctx) error {
	name, ref, handled, err := findUserParam(c)
	if handled {
		return err
	}
	if _, err := engine.DeleteUser(name, ref.Email); err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(marten.M{
		"message": "User deleted successfully",
	})
}
