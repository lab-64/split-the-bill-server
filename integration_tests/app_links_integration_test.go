package integration_tests

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// getPage performs a GET request without session and returns the status and body.
func getPage(t *testing.T, route string) (int, string) {
	resp, err := app.Test(httptest.NewRequest(http.MethodGet, route, nil), -1)
	require.NoError(t, err)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, string(body)
}

// inProjectRoot runs the test in the project root, where the server finds its pages.
func inProjectRoot(t *testing.T) {
	dir, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(".."))
	t.Cleanup(func() { require.NoError(t, os.Chdir(dir)) })
}

func TestJoinPage(t *testing.T) {
	inProjectRoot(t)
	owner := newUser(t)
	group := newGroup(t, owner, "")
	code := group.InvitationID.String()

	// the page is public and shows the code, but nothing about the group
	status, body := getPage(t, "/join/"+code)
	require.Equal(t, http.StatusOK, status)
	assert.Contains(t, body, `<div class="code" id="code">`+code+`</div>`)
	assert.Contains(t, body, "intent://splitit.lab64.eu/join/"+code+"#Intent;scheme=https;package=eu.lab64.split_the_bill;")
	assert.Contains(t, body, "https://play.google.com/store/apps/details?id=eu.lab64.split_the_bill")
	assert.NotContains(t, body, "Test Group", "Group details must not be shown")
	assert.NotContains(t, body, owner.Email, "Group details must not be shown")

	// upper case codes are accepted, the app store link is optional
	t.Setenv("APP_STORE_URL", "")
	status, body = getPage(t, "/join/"+strings.ToUpper(code))
	assert.Equal(t, http.StatusOK, status)
	assert.Contains(t, body, `id="code">`+code+`<`)
	assert.NotContains(t, body, "App Store")
	t.Setenv("APP_STORE_URL", "https://apps.apple.com/app/id123")
	_, body = getPage(t, "/join/"+code)
	assert.Contains(t, body, `href="https://apps.apple.com/app/id123"`)
	// unsafe URLs are not used as link
	t.Setenv("APP_STORE_URL", "javascript:alert(1)")
	_, body = getPage(t, "/join/"+code)
	assert.NotContains(t, body, "javascript:alert")

	// invalid codes show a message instead of the code, without breaking the page
	status, body = getPage(t, "/join/%3Cscript%3Ealert(1)%3Cscript%3E")
	assert.Equal(t, http.StatusNotFound, status)
	assert.Contains(t, body, "This invitation link is not valid")
	assert.NotContains(t, body, "<script>alert")
	assert.NotContains(t, body, "intent://")

	// unknown but valid codes show the page as well (the app reports if the invitation does not exist)
	status, _ = getPage(t, "/join/"+uuid.New().String())
	assert.Equal(t, http.StatusOK, status)
}

func TestAppleAppSiteAssociation(t *testing.T) {
	t.Setenv("IOS_TEAM_ID", "")
	status, _ := getPage(t, "/.well-known/apple-app-site-association")
	assert.Equal(t, http.StatusNotFound, status, "Without team id there is no association")

	t.Setenv("IOS_TEAM_ID", "ABCDE12345")
	resp, err := app.Test(httptest.NewRequest(http.MethodGet, "/.well-known/apple-app-site-association", nil), -1)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Contains(t, resp.Header.Get("Content-Type"), "application/json")
	var association struct {
		Applinks struct {
			Details []struct {
				AppIDs     []string            `json:"appIDs"`
				Components []map[string]string `json:"components"`
				AppID      string              `json:"appID"`
				Paths      []string            `json:"paths"`
			} `json:"details"`
		} `json:"applinks"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&association))
	require.Equal(t, 1, len(association.Applinks.Details))
	detail := association.Applinks.Details[0]
	assert.Equal(t, []string{"ABCDE12345.eu.lab64.splitTheBill"}, detail.AppIDs)
	assert.Equal(t, "/join/*", detail.Components[0]["/"])
	assert.Equal(t, "ABCDE12345.eu.lab64.splitTheBill", detail.AppID)
	assert.Equal(t, []string{"/join/*"}, detail.Paths)
}
