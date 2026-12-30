package integration_tests

import (
	"bytes"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"split-the-bill-server/domain/model"
	"split-the-bill-server/presentation/dto"
	"split-the-bill-server/presentation/middleware"
	"split-the-bill-server/storage/database/entity"
	"testing"
	"time"
)

const testPassword = "Correct-Horse-Battery-9"

type testUser struct {
	ID     uuid.UUID
	Email  string
	Cookie *http.Cookie
}

// request performs a http request and decodes the "data" field of the response into data (if not nil).
func request(t *testing.T, method string, route string, body interface{}, cookie *http.Cookie, data interface{}) *http.Response {
	inputJSON, _ := json.Marshal(body)
	req := httptest.NewRequest(method, route, bytes.NewReader(inputJSON))
	req.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	resp, err := app.Test(req, -1)
	require.NoError(t, err)
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	if data != nil && resp.StatusCode < 300 {
		var envelope struct {
			Data json.RawMessage `json:"data"`
		}
		require.NoError(t, json.Unmarshal(raw, &envelope), string(raw))
		require.NoError(t, json.Unmarshal(envelope.Data, data), string(raw))
	}
	return resp
}

// login logs in with the given credentials and returns the session cookie, or nil if the login failed.
func login(t *testing.T, email string, password string) *http.Cookie {
	resp := request(t, http.MethodPost, "/api/user/login", dto.UserInput{Email: email, Password: password}, nil, nil)
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	for _, cookie := range resp.Cookies() {
		if cookie.Name == middleware.SessionCookieName {
			return cookie
		}
	}
	return nil
}

// newUser registers and logs in a new user.
func newUser(t *testing.T) testUser {
	email := uuid.New().String() + "@example.com"
	var user dto.UserCoreOutput
	resp := request(t, http.MethodPost, "/api/user", dto.UserInput{Email: email, Password: testPassword, Username: "Tester"}, nil, &user)
	require.Equal(t, http.StatusCreated, resp.StatusCode)
	cookie := login(t, email, testPassword)
	require.NotNil(t, cookie)
	return testUser{ID: user.ID, Email: email, Cookie: cookie}
}

// newGroup creates a group owned by owner and lets all members join via invitation.
func newGroup(t *testing.T, owner testUser, currency string, members ...testUser) dto.GroupDetailedOutput {
	var group dto.GroupDetailedOutput
	resp := request(t, http.MethodPost, "/api/group", dto.GroupInput{OwnerID: owner.ID, Name: "Test Group", Currency: currency}, owner.Cookie, &group)
	require.Equal(t, http.StatusCreated, resp.StatusCode)
	for _, member := range members {
		resp = request(t, http.MethodPost, "/api/group/invitation/"+group.InvitationID.String()+"/accept", nil, member.Cookie, nil)
		require.Equal(t, http.StatusOK, resp.StatusCode)
	}
	return group
}

// newBill creates a bill with a single item paid by owner.
func newBill(t *testing.T, owner testUser, groupID uuid.UUID, price float64, contributors ...uuid.UUID) dto.BillDetailedOutput {
	var bill dto.BillDetailedOutput
	resp := request(t, http.MethodPost, "/api/bill", dto.BillCreate{
		OwnerID: owner.ID,
		Name:    "Test Bill",
		Date:    time.Now(),
		GroupID: groupID,
		Items:   []dto.ItemInput{{Name: "Item", Price: price, Contributors: contributors}},
	}, owner.Cookie, &bill)
	require.Equal(t, http.StatusCreated, resp.StatusCode)
	return bill
}

func getGroup(t *testing.T, user testUser, groupID uuid.UUID) dto.GroupDetailedOutput {
	var group dto.GroupDetailedOutput
	resp := request(t, http.MethodGet, "/api/group/"+groupID.String(), nil, user.Cookie, &group)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	return group
}

func isMember(group dto.GroupDetailedOutput, userID uuid.UUID) bool {
	for _, member := range group.Members {
		if member.ID == userID {
			return true
		}
	}
	return false
}

////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////
// Leave group
////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

func TestLeaveGroup(t *testing.T) {
	owner, member := newUser(t), newUser(t)
	group := newGroup(t, owner, "", member)
	leaveRoute := "/api/group/" + group.ID.String() + "/leave"

	// member owes 15 to the owner
	debtBill := newBill(t, owner, group.ID, 30, owner.ID, member.ID)
	resp := request(t, http.MethodPost, leaveRoute, nil, member.Cookie, nil)
	assert.Equal(t, http.StatusConflict, resp.StatusCode, "Leaving with open debt must be rejected")

	// the owner can not leave
	resp = request(t, http.MethodPost, leaveRoute, nil, owner.Cookie, nil)
	assert.Equal(t, http.StatusConflict, resp.StatusCode, "Owner must not be able to leave")

	// member pays 15 for the owner -> settled
	creditBill := newBill(t, member, group.ID, 15, owner.ID)
	resp = request(t, http.MethodPost, leaveRoute, nil, member.Cookie, nil)
	assert.Equal(t, http.StatusOK, resp.StatusCode, "Leaving with settled balance must succeed")

	// bills stay, the member is gone and the balances of the remaining members did not change
	stored := getGroup(t, owner, group.ID)
	assert.False(t, isMember(stored, member.ID), "Member must be removed")
	assert.Equal(t, 2, len(stored.Bills), "Bills must stay in the group")
	assert.True(t, model.IsSettled(stored.Balance[owner.ID]), "Owner balance must stay settled")

	// the former member can not see the group anymore, without being logged out (403 instead of 401)
	resp = request(t, http.MethodGet, "/api/group/"+group.ID.String(), nil, member.Cookie, nil)
	assert.Equal(t, http.StatusForbidden, resp.StatusCode)
	resp = request(t, http.MethodGet, "/api/bill/"+debtBill.ID.String(), nil, member.Cookie, nil)
	assert.Equal(t, http.StatusForbidden, resp.StatusCode)

	// leaving twice is rejected
	resp = request(t, http.MethodPost, leaveRoute, nil, member.Cookie, nil)
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)

	// the balance of the former member must not change anymore
	resp = request(t, http.MethodPut, "/api/bill/"+debtBill.ID.String(), dto.BillUpdate{
		UpdatedAt: debtBill.UpdatedAt,
		Name:      debtBill.Name,
		Date:      debtBill.Date,
		Items:     []dto.ItemInput{{Name: "Item", Price: 60, Contributors: []uuid.UUID{owner.ID, member.ID}}},
	}, owner.Cookie, nil)
	assert.Equal(t, http.StatusConflict, resp.StatusCode, "Changing the share of a former member must be rejected")

	resp = request(t, http.MethodDelete, "/api/bill/"+debtBill.ID.String(), nil, owner.Cookie, nil)
	assert.Equal(t, http.StatusConflict, resp.StatusCode, "Deleting a bill with a former member must be rejected")

	resp = request(t, http.MethodPut, "/api/bill/"+creditBill.ID.String()+"/contribution", dto.ContributionInput{
		Contribution: []dto.HasContributed{{ItemID: creditBill.Items[0].ID, Contributed: false}},
	}, owner.Cookie, nil)
	assert.Equal(t, http.StatusConflict, resp.StatusCode, "Removing a contribution to an item of a former member must be rejected")

	// new bills can not include former members
	resp = request(t, http.MethodPost, "/api/bill", dto.BillCreate{
		OwnerID: owner.ID, Name: "New", Date: time.Now(), GroupID: group.ID,
		Items: []dto.ItemInput{{Name: "Item", Price: 10, Contributors: []uuid.UUID{member.ID}}},
	}, owner.Cookie, nil)
	assert.Equal(t, http.StatusConflict, resp.StatusCode, "New bills must only include members")

	// changes without effect on the former member are still possible
	resp = request(t, http.MethodPut, "/api/bill/"+debtBill.ID.String(), dto.BillUpdate{
		UpdatedAt: debtBill.UpdatedAt,
		Name:      "Renamed",
		Date:      debtBill.Date,
		Items:     []dto.ItemInput{{Name: "Item", Price: 30, Contributors: []uuid.UUID{owner.ID, member.ID}}},
	}, owner.Cookie, nil)
	assert.Equal(t, http.StatusOK, resp.StatusCode, "Renaming a bill must still be possible")
}

////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////
// Currency
////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

func TestGroupCurrency(t *testing.T) {
	owner := newUser(t)

	// groups without currency keep the old behaviour (empty currency)
	legacy := newGroup(t, owner, "")
	assert.Equal(t, "", getGroup(t, owner, legacy.ID).Currency)

	group := newGroup(t, owner, "CHF")
	assert.Equal(t, "CHF", group.Currency)
	bill := newBill(t, owner, group.ID, 10, owner.ID)
	assert.Equal(t, "CHF", bill.Currency, "Bills must have the group currency")

	// older clients do not send a currency, it must not be removed
	resp := request(t, http.MethodPut, "/api/group/"+group.ID.String(), dto.GroupInput{OwnerID: owner.ID, Name: "Renamed"}, owner.Cookie, nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	stored := getGroup(t, owner, group.ID)
	assert.Equal(t, "CHF", stored.Currency, "Currency must be kept")
	assert.Equal(t, "CHF", stored.Bills[0].Currency)

	resp = request(t, http.MethodPut, "/api/group/"+group.ID.String(), dto.GroupInput{OwnerID: owner.ID, Name: "Renamed", Currency: "EUR"}, owner.Cookie, nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, "EUR", getGroup(t, owner, group.ID).Currency)

	resp = request(t, http.MethodPut, "/api/group/"+group.ID.String(), dto.GroupInput{OwnerID: owner.ID, Name: "Renamed", Currency: "euro"}, owner.Cookie, nil)
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode, "Invalid currency must be rejected")

	// settled transactions show the group currency
	other := newUser(t)
	resp = request(t, http.MethodPost, "/api/group/invitation/"+group.InvitationID.String()+"/accept", nil, other.Cookie, nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	newBill(t, owner, group.ID, 10, other.ID)
	var transaction dto.GroupTransactionOutput
	resp = request(t, http.MethodPost, "/api/group/"+group.ID.String()+"/transaction/", nil, owner.Cookie, &transaction)
	require.Equal(t, http.StatusCreated, resp.StatusCode)
	assert.Equal(t, "EUR", transaction.Currency)
}

////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////
// Delete account
////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

func TestDeleteAccount(t *testing.T) {
	owner, leaving := newUser(t), newUser(t)
	group := newGroup(t, owner, "", leaving)
	// group of the leaving user without other members
	soloGroup := newGroup(t, leaving, "")
	newBill(t, leaving, soloGroup.ID, 5, leaving.ID)
	deleteRoute := "/api/user/" + leaving.ID.String()

	// another user can not delete the account
	resp := request(t, http.MethodDelete, deleteRoute, nil, owner.Cookie, nil)
	assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)

	// open debt blocks the deletion
	newBill(t, owner, group.ID, 20, leaving.ID)
	resp = request(t, http.MethodDelete, deleteRoute, nil, leaving.Cookie, nil)
	assert.Equal(t, http.StatusConflict, resp.StatusCode, "Deleting with open debt must be rejected")

	// settle: the leaving user pays 20 for the owner
	paidBill := newBill(t, leaving, group.ID, 20, owner.ID)

	// owning a group with other members blocks the deletion
	ownedGroup := newGroup(t, leaving, "", owner)
	resp = request(t, http.MethodDelete, deleteRoute, nil, leaving.Cookie, nil)
	assert.Equal(t, http.StatusConflict, resp.StatusCode, "Deleting while owning groups with members must be rejected")
	resp = request(t, http.MethodPut, "/api/group/"+ownedGroup.ID.String(), dto.GroupInput{OwnerID: owner.ID, Name: "Handed over"}, leaving.Cookie, nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)

	resp = request(t, http.MethodDelete, deleteRoute, nil, leaving.Cookie, nil)
	require.Equal(t, http.StatusOK, resp.StatusCode, "Deletion with settled balances must succeed")

	// personal data is removed
	var stored entity.User
	require.NoError(t, db.Context.Take(&stored, "id = ?", leaving.ID).Error)
	assert.Equal(t, model.DeletedUsername, stored.Username)
	assert.NotEqual(t, leaving.Email, stored.Email)
	var credentials int64
	db.Context.Model(&entity.Credentials{}).Where("user_id = ?", leaving.ID).Count(&credentials)
	assert.Equal(t, int64(0), credentials, "Credentials must be deleted")
	var cookies int64
	db.Context.Model(&entity.AuthCookie{}).Where("user_id = ?", leaving.ID).Count(&cookies)
	assert.Equal(t, int64(0), cookies, "Sessions must be deleted")
	assert.Nil(t, login(t, leaving.Email, testPassword), "Login must fail")
	resp = request(t, http.MethodGet, "/api/group/"+group.ID.String(), nil, leaving.Cookie, nil)
	assert.Equal(t, http.StatusUnauthorized, resp.StatusCode, "Old session must be invalid")

	// bills of the deleted user stay, the balances of the others did not change
	shared := getGroup(t, owner, group.ID)
	assert.False(t, isMember(shared, leaving.ID))
	assert.Equal(t, 2, len(shared.Bills), "Bills must stay")
	assert.True(t, model.IsSettled(shared.Balance[owner.ID]), "Owner balance must not change")
	for _, bill := range shared.Bills {
		if bill.ID == paidBill.ID {
			assert.Equal(t, model.DeletedUsername, bill.Owner.Username)
		}
	}

	// the group without other members is deleted, the handed over group stays
	var soloGroups int64
	db.Context.Model(&entity.Group{}).Where("id = ?", soloGroup.ID).Count(&soloGroups)
	assert.Equal(t, int64(0), soloGroups, "Group without other members must be deleted")
	handedOver := getGroup(t, owner, ownedGroup.ID)
	assert.Equal(t, owner.ID, handedOver.Owner.ID)

	// the email can be used for a new account
	resp = request(t, http.MethodPost, "/api/user", dto.UserInput{Email: leaving.Email, Password: testPassword}, nil, nil)
	assert.Equal(t, http.StatusCreated, resp.StatusCode)
}

////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////
// Password reset
////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

var resetCodeRegex = regexp.MustCompile(`\b\d{6}\b`)

func requestReset(t *testing.T, email string) *http.Response {
	return request(t, http.MethodPost, "/api/user/password-reset/request", dto.PasswordResetRequestInput{Email: email}, nil, nil)
}

func confirmReset(t *testing.T, email string, code string, password string) *http.Response {
	return request(t, http.MethodPost, "/api/user/password-reset/confirm", dto.PasswordResetConfirmInput{Email: email, Code: code, Password: password}, nil, nil)
}

func TestPasswordReset(t *testing.T) {
	user := newUser(t)
	mailer.SentTo, mailer.SentBodies = nil, nil

	// unknown emails get the same response, without email
	resp := requestReset(t, "unknown-"+uuid.New().String()+"@example.com")
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, 0, len(mailer.SentTo))

	resp = requestReset(t, user.Email)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, 1, len(mailer.SentTo))
	assert.Equal(t, user.Email, mailer.SentTo[0])
	code := resetCodeRegex.FindString(mailer.SentBodies[0])
	require.NotEmpty(t, code, "Email must contain the code")

	// a second request right away does not send another code
	requestReset(t, user.Email)
	assert.Equal(t, 1, len(mailer.SentTo))

	// wrong code and weak password are rejected
	wrongCode := "000000"
	if code == wrongCode {
		wrongCode = "111111"
	}
	newPassword := "Another-Secure-Pass-42"
	assert.Equal(t, http.StatusBadRequest, confirmReset(t, user.Email, wrongCode, newPassword).StatusCode)
	assert.Equal(t, http.StatusBadRequest, confirmReset(t, user.Email, code, "123").StatusCode)

	resp = confirmReset(t, user.Email, code, newPassword)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Nil(t, login(t, user.Email, testPassword), "Old password must not work")
	assert.NotNil(t, login(t, user.Email, newPassword), "New password must work")

	// the code can only be used once
	assert.Equal(t, http.StatusBadRequest, confirmReset(t, user.Email, code, "Yet-Another-Pass-77").StatusCode)
}

func TestPasswordReset_LimitsAndExpiry(t *testing.T) {
	user := newUser(t)
	mailer.SentTo, mailer.SentBodies = nil, nil
	require.Equal(t, http.StatusOK, requestReset(t, user.Email).StatusCode)
	code := resetCodeRegex.FindString(mailer.SentBodies[0])
	wrongCode := "000000"
	if code == wrongCode {
		wrongCode = "111111"
	}

	// after the maximum number of attempts even the correct code is rejected
	for i := 0; i < model.PasswordResetMaxAttempts; i++ {
		confirmReset(t, user.Email, wrongCode, "Another-Secure-Pass-42")
	}
	assert.Equal(t, http.StatusBadRequest, confirmReset(t, user.Email, code, "Another-Secure-Pass-42").StatusCode)

	// expired codes are rejected
	require.NoError(t, db.Context.Model(&entity.PasswordResetCode{}).Where("user_id = ?", user.ID).
		Updates(map[string]interface{}{"created_at": time.Now().Add(-time.Hour), "expires_at": time.Now().Add(-time.Minute), "attempts": 0}).Error)
	assert.Equal(t, http.StatusBadRequest, confirmReset(t, user.Email, code, "Another-Secure-Pass-42").StatusCode)
	assert.NotNil(t, login(t, user.Email, testPassword), "Password must be unchanged")

	// a still valid code is replaced after the resend delay, and the delay applies to the new code as well
	requestReset(t, user.Email)
	require.Equal(t, 2, len(mailer.SentTo))
	require.NoError(t, db.Context.Model(&entity.PasswordResetCode{}).Where("user_id = ?", user.ID).
		Update("created_at", time.Now().Add(-2*model.PasswordResetResendDelay)).Error)
	requestReset(t, user.Email)
	require.Equal(t, 3, len(mailer.SentTo))
	requestReset(t, user.Email)
	assert.Equal(t, 3, len(mailer.SentTo), "Replaced code must restart the resend delay")

	// users without account get no email
	var lightUser dto.UserCoreOutput
	resp := request(t, http.MethodPost, "/api/user/noaccount", dto.LightUserInput{Username: "Light"}, nil, &lightUser)
	require.Equal(t, http.StatusCreated, resp.StatusCode)
	mailer.SentTo = nil
	requestReset(t, lightUser.Email)
	assert.Equal(t, 0, len(mailer.SentTo))
}

////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////
// Invitation
////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

func TestGroupInvitation(t *testing.T) {
	owner, member, outsider := newUser(t), newUser(t), newUser(t)
	group := newGroup(t, owner, "EUR", member)
	newBill(t, owner, group.ID, 30, owner.ID, member.ID)
	invitationRoute := "/api/group/invitation/" + group.InvitationID.String()

	// the invitation code alone does not reveal members, bills and balances
	var groups []dto.GroupDetailedOutput
	resp := request(t, http.MethodGet, "/api/group?invitationId="+group.InvitationID.String(), nil, outsider.Cookie, &groups)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Empty(t, groups, "Non-members must not get the group by invitation")
	resp = request(t, http.MethodGet, "/api/group?invitationId="+group.InvitationID.String(), nil, member.Cookie, &groups)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, 1, len(groups), "Members still get their group by invitation")

	// the preview only contains public data
	var invitation dto.GroupInvitationOutput
	resp = request(t, http.MethodGet, invitationRoute, nil, outsider.Cookie, &invitation)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, group.ID, invitation.GroupID)
	assert.Equal(t, "Test Group", invitation.GroupName)
	assert.Equal(t, "Tester", invitation.OwnerName)
	assert.Equal(t, 2, invitation.MemberCount)
	assert.Equal(t, "EUR", invitation.Currency)
	assert.False(t, invitation.IsMember)
	var raw json.RawMessage
	request(t, http.MethodGet, invitationRoute, nil, outsider.Cookie, &raw)
	assert.NotContains(t, string(raw), "@", "Preview must not contain emails")

	// unknown and invalid codes
	unknownRoute := "/api/group/invitation/" + uuid.New().String()
	assert.Equal(t, http.StatusNotFound, request(t, http.MethodGet, unknownRoute, nil, outsider.Cookie, nil).StatusCode)
	assert.Equal(t, http.StatusNotFound, request(t, http.MethodPost, unknownRoute+"/accept", nil, outsider.Cookie, nil).StatusCode)
	assert.Equal(t, http.StatusBadRequest, request(t, http.MethodGet, "/api/group/invitation/not-a-code", nil, outsider.Cookie, nil).StatusCode)

	// joining returns the group, joining twice is rejected without changing anything (and without logging out)
	resp = request(t, http.MethodPost, invitationRoute+"/accept", nil, outsider.Cookie, &invitation)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, group.ID, invitation.GroupID)
	assert.True(t, invitation.IsMember)
	assert.Equal(t, 3, invitation.MemberCount)
	assert.True(t, isMember(getGroup(t, outsider, group.ID), outsider.ID))
	assert.Equal(t, http.StatusConflict, request(t, http.MethodPost, invitationRoute+"/accept", nil, outsider.Cookie, nil).StatusCode)
	assert.Equal(t, 3, len(getGroup(t, owner, group.ID).Members))

	resp = request(t, http.MethodGet, invitationRoute, nil, outsider.Cookie, &invitation)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.True(t, invitation.IsMember)
}

////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////
// Settle up
////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

func toExpected(transactions []dto.TransactionOutput) *[]dto.TransactionInput {
	expected := make([]dto.TransactionInput, len(transactions))
	for i, transaction := range transactions {
		expected[i] = dto.TransactionInput{DebtorID: transaction.Debtor.ID, CreditorID: transaction.Creditor.ID, Amount: transaction.Amount}
	}
	return &expected
}

func TestSettleUp(t *testing.T) {
	owner, a, b := newUser(t), newUser(t), newUser(t)
	group := newGroup(t, owner, "EUR", a, b)
	previewRoute := "/api/group/" + group.ID.String() + "/transaction/preview"
	settleRoute := "/api/group/" + group.ID.String() + "/transaction/"
	// a and b owe the owner 10 each
	newBill(t, owner, group.ID, 30, owner.ID, a.ID, b.ID)

	// members see the payments with names, nothing is settled by the preview
	var preview []dto.TransactionOutput
	resp := request(t, http.MethodGet, previewRoute, nil, a.Cookie, &preview)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, 2, len(preview))
	for _, transaction := range preview {
		assert.Equal(t, owner.ID, transaction.Creditor.ID)
		assert.Equal(t, "Tester", transaction.Creditor.Username, "Preview must contain user data")
		assert.InDelta(t, 10, transaction.Amount, 0.001)
	}
	assert.Equal(t, 1, len(getGroup(t, owner, group.ID).Bills), "Preview must not settle the group")

	// non-members can not see the payments, without being logged out
	resp = request(t, http.MethodGet, previewRoute, nil, newUser(t).Cookie, nil)
	assert.Equal(t, http.StatusForbidden, resp.StatusCode)

	// the group changed after the preview: settling with the old payments is rejected
	newBill(t, a, group.ID, 6, b.ID)
	resp = request(t, http.MethodPost, settleRoute, dto.GroupTransactionInput{ExpectedTransactions: toExpected(preview)}, owner.Cookie, nil)
	assert.Equal(t, http.StatusConflict, resp.StatusCode)
	assert.Equal(t, 2, len(getGroup(t, owner, group.ID).Bills), "Nothing must be settled")

	// settling with the current preview creates exactly the shown payments
	resp = request(t, http.MethodGet, previewRoute, nil, owner.Cookie, &preview)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var settled dto.GroupTransactionOutput
	resp = request(t, http.MethodPost, settleRoute, dto.GroupTransactionInput{ExpectedTransactions: toExpected(preview)}, owner.Cookie, &settled)
	require.Equal(t, http.StatusCreated, resp.StatusCode)
	require.Equal(t, len(preview), len(settled.Transactions))
	for i := range preview {
		assert.Equal(t, preview[i].Debtor.ID, settled.Transactions[i].Debtor.ID)
		assert.Equal(t, preview[i].Creditor.ID, settled.Transactions[i].Creditor.ID)
		assert.InDelta(t, preview[i].Amount, settled.Transactions[i].Amount, 0.001)
	}
	assert.Equal(t, 0, len(getGroup(t, owner, group.ID).Bills))

	// older clients settle without expected payments
	newBill(t, owner, group.ID, 10, a.ID)
	resp = request(t, http.MethodPost, settleRoute, map[string]interface{}{}, owner.Cookie, nil)
	assert.Equal(t, http.StatusCreated, resp.StatusCode)

	// an empty preview (nothing to pay) only settles if there is still nothing to pay
	newBill(t, owner, group.ID, 10, owner.ID)
	resp = request(t, http.MethodGet, previewRoute, nil, owner.Cookie, &preview)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, 0, len(preview))
	newBill(t, owner, group.ID, 10, b.ID)
	resp = request(t, http.MethodPost, settleRoute, dto.GroupTransactionInput{ExpectedTransactions: toExpected(preview)}, owner.Cookie, nil)
	assert.Equal(t, http.StatusConflict, resp.StatusCode, "Empty preview must not settle new debts")
}

func getTransactions(t *testing.T, user testUser) []dto.GroupTransactionOutput {
	var transactions []dto.GroupTransactionOutput
	resp := request(t, http.MethodGet, "/api/group/transaction/?userId="+user.ID.String(), nil, user.Cookie, &transactions)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	return transactions
}

func TestTransactionsAfterLeaving(t *testing.T) {
	owner, a, b := newUser(t), newUser(t), newUser(t)
	group := newGroup(t, owner, "EUR", a, b)
	// a and b owe the owner 10 each, the group is settled with two payments
	newBill(t, owner, group.ID, 30, owner.ID, a.ID, b.ID)
	var preview []dto.TransactionOutput
	require.Equal(t, http.StatusOK, request(t, http.MethodGet, "/api/group/"+group.ID.String()+"/transaction/preview", nil, owner.Cookie, &preview).StatusCode)
	require.Equal(t, http.StatusCreated, request(t, http.MethodPost, "/api/group/"+group.ID.String()+"/transaction/",
		dto.GroupTransactionInput{ExpectedTransactions: toExpected(preview)}, owner.Cookie, nil).StatusCode)
	// a group a never was a member of
	other := newGroup(t, owner, "", b)
	newBill(t, owner, other.ID, 20, owner.ID, b.ID)
	require.Equal(t, http.StatusOK, request(t, http.MethodGet, "/api/group/"+other.ID.String()+"/transaction/preview", nil, owner.Cookie, &preview).StatusCode)
	require.Equal(t, http.StatusCreated, request(t, http.MethodPost, "/api/group/"+other.ID.String()+"/transaction/",
		dto.GroupTransactionInput{ExpectedTransactions: toExpected(preview)}, owner.Cookie, nil).StatusCode)

	require.Equal(t, http.StatusOK, request(t, http.MethodPost, "/api/group/"+group.ID.String()+"/leave", nil, a.Cookie, nil).StatusCode)

	// after leaving, a still sees the own payment, but not the payments of the other members
	transactions := getTransactions(t, a)
	require.Equal(t, 1, len(transactions), "Only the settlement of the left group, not of other groups")
	assert.Equal(t, group.ID, transactions[0].GroupID)
	assert.Equal(t, "Test Group", transactions[0].GroupName)
	assert.Equal(t, "EUR", transactions[0].Currency)
	require.Equal(t, 1, len(transactions[0].Transactions), "Payments of other members must not be shown")
	assert.Equal(t, a.ID, transactions[0].Transactions[0].Debtor.ID)
	assert.Equal(t, owner.ID, transactions[0].Transactions[0].Creditor.ID)
	assert.InDelta(t, 10, transactions[0].Transactions[0].Amount, 0.001)

	// members still see all payments of their groups
	for _, user := range []testUser{owner, b} {
		transactions = getTransactions(t, user)
		require.Equal(t, 2, len(transactions))
		for _, transaction := range transactions {
			if transaction.GroupID == group.ID {
				assert.Equal(t, 2, len(transaction.Transactions), "Members must see all payments")
			}
		}
	}

	// after joining again, all payments of the group are shown again
	require.Equal(t, http.StatusOK, request(t, http.MethodPost, "/api/group/invitation/"+group.InvitationID.String()+"/accept", nil, a.Cookie, nil).StatusCode)
	transactions = getTransactions(t, a)
	require.Equal(t, 1, len(transactions))
	assert.Equal(t, 2, len(transactions[0].Transactions))
}
