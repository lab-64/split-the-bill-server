package domain

import "errors"

var ErrNotAuthorized = errors.New("not Authorized")
var InvalidCredentials = errors.New("invalid credentials")
var ErrConcurrentModification = errors.New("concurrent modification")
var ErrOwnerNotMember = errors.New("owner must be a group member")
var ErrNotMember = errors.New("user is not a member of the group")
var ErrOwnerCannotLeave = errors.New("the owner can not leave the group, transfer the ownership to another member or delete the group")
var ErrUnsettledBalance = errors.New("balance is not settled")
var ErrOwnsGroupsWithMembers = errors.New("the user still owns groups with other members, transfer the ownership first")
var ErrFormerMemberAffected = errors.New("the change would affect the balance of a user who is not a member of the group")
var ErrInvalidResetCode = errors.New("invalid or expired reset code")
var ErrMailNotConfigured = errors.New("sending emails is not configured")
var ErrSettlementChanged = errors.New("the group changed in the meantime, please check the payments again")
var ErrInvitationNotFound = errors.New("invitation not found, please check the invitation code")
var ErrAlreadyMember = errors.New("you are already a member of this group")
