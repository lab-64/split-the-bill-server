package impl

import (
	"github.com/google/uuid"
	. "split-the-bill-server/domain"
	"split-the-bill-server/domain/converter"
	"split-the-bill-server/domain/model"
	. "split-the-bill-server/domain/service"
	"split-the-bill-server/presentation/dto"
	"split-the-bill-server/storage"
	"time"
)

type GroupService struct {
	groupStorage storage.IGroupStorage
}

func NewGroupService(groupStorage *storage.IGroupStorage) IGroupService {
	return &GroupService{groupStorage: *groupStorage}
}

func (g *GroupService) Create(requesterID uuid.UUID, groupDTO dto.GroupInput) (dto.GroupDetailedOutput, error) {
	// Authorization
	if requesterID != groupDTO.OwnerID {
		return dto.GroupDetailedOutput{}, ErrNotAuthorized
	}

	// create group with the only member being the owner
	group := model.CreateGroup(uuid.New(), groupDTO, []uuid.UUID{groupDTO.OwnerID})

	// store group in db
	group, err := g.groupStorage.AddGroup(group)
	if err != nil {
		return dto.GroupDetailedOutput{}, err
	}

	return converter.ToGroupDetailedDTO(group), nil
}

func (g *GroupService) Update(requesterID uuid.UUID, groupID uuid.UUID, groupDTO dto.GroupInput) (dto.GroupDetailedOutput, error) {
	group, err := g.groupStorage.GetGroupByID(groupID)

	if err != nil {
		return dto.GroupDetailedOutput{}, err
	}

	// Authorization
	if requesterID != group.Owner.ID {
		return dto.GroupDetailedOutput{}, ErrNotAuthorized
	}

	// new owner must be a member of the group
	if !group.IsMember(groupDTO.OwnerID) {
		return dto.GroupDetailedOutput{}, ErrOwnerNotMember
	}

	// Update fields
	group.Name = groupDTO.Name
	group.Owner.ID = groupDTO.OwnerID
	// currency is optional, older clients do not send it
	if groupDTO.Currency != "" {
		group.Currency = groupDTO.Currency
	}

	group, err = g.groupStorage.UpdateGroup(group)
	if err != nil {
		return dto.GroupDetailedOutput{}, err
	}

	return converter.ToGroupDetailedDTO(group), err
}

func (g *GroupService) GetByID(requesterID uuid.UUID, id uuid.UUID) (dto.GroupDetailedOutput, error) {
	group, err := g.groupStorage.GetGroupByID(id)
	if err != nil {
		return dto.GroupDetailedOutput{}, err
	}
	// Authorization
	if !group.IsMember(requesterID) {
		return dto.GroupDetailedOutput{}, ErrNotAuthorized
	}

	group.SortBillsByDate()
	balance := group.CalculateBalance()
	group.Balance = balance
	return converter.ToGroupDetailedDTO(group), nil
}

func (g *GroupService) GetAll(requesterID uuid.UUID, userID uuid.UUID, invitationID uuid.UUID) ([]dto.GroupDetailedOutput, error) {
	// Authorization
	if userID != uuid.Nil && requesterID != userID {
		return nil, ErrNotAuthorized
	}
	// only the requester's own groups are returned, also when filtering by invitation
	// (the invitation code alone must not reveal members, bills and balances)
	if userID == uuid.Nil {
		userID = requesterID
	}
	groups, err := g.groupStorage.GetGroups(userID, invitationID)
	if err != nil {
		return nil, err
	}

	var groupsDTO []dto.GroupDetailedOutput
	for _, group := range groups {
		group.SortBillsByDate()
		balance := group.CalculateBalance()
		group.Balance = balance
		groupsDTO = append(groupsDTO, converter.ToGroupDetailedDTO(group))
	}

	return groupsDTO, nil
}

func (g *GroupService) Delete(requesterID uuid.UUID, id uuid.UUID) error {
	// get group
	group, err := g.groupStorage.GetGroupByID(id)
	if err != nil {
		return err
	}
	// Authorization
	if requesterID != group.Owner.ID {
		return ErrNotAuthorized
	}

	// delete group
	return g.groupStorage.DeleteGroup(id)
}

func (g *GroupService) getGroupByInvitation(invitationID uuid.UUID) (model.Group, error) {
	groups, err := g.groupStorage.GetGroups(uuid.Nil, invitationID)
	if err != nil {
		return model.Group{}, err
	}
	if len(groups) == 0 {
		return model.Group{}, ErrInvitationNotFound
	}
	return groups[0], nil
}

func (g *GroupService) GetInvitation(requesterID uuid.UUID, invitationID uuid.UUID) (dto.GroupInvitationOutput, error) {
	group, err := g.getGroupByInvitation(invitationID)
	if err != nil {
		return dto.GroupInvitationOutput{}, err
	}
	return converter.ToGroupInvitationDTO(group, requesterID), nil
}

func (g *GroupService) AcceptGroupInvitation(invitationID uuid.UUID, userID uuid.UUID) (dto.GroupInvitationOutput, error) {
	group, err := g.getGroupByInvitation(invitationID)
	if err != nil {
		return dto.GroupInvitationOutput{}, err
	}
	if group.IsMember(userID) {
		return dto.GroupInvitationOutput{}, ErrAlreadyMember
	}
	if err = g.groupStorage.AcceptGroupInvitation(invitationID, userID); err != nil {
		return dto.GroupInvitationOutput{}, err
	}
	invitation := converter.ToGroupInvitationDTO(group, userID)
	invitation.IsMember = true
	invitation.MemberCount++
	return invitation, nil
}

func (g *GroupService) Leave(requesterID uuid.UUID, groupID uuid.UUID) error {
	group, err := g.groupStorage.GetGroupByID(groupID)
	if err != nil {
		return err
	}
	if !group.IsMember(requesterID) {
		return ErrNotMember
	}
	// the owner has to transfer the ownership or delete the group
	if requesterID == group.Owner.ID {
		return ErrOwnerCannotLeave
	}
	// leaving with open debts or credits would change the balances of the remaining members
	balance := group.CalculateBalance()
	if !model.IsSettled(balance[requesterID]) {
		return ErrUnsettledBalance
	}

	return g.groupStorage.RemoveMember(groupID, requesterID)
}

func (g *GroupService) PreviewGroupTransaction(requesterID uuid.UUID, groupID uuid.UUID) ([]dto.TransactionOutput, error) {
	group, err := g.groupStorage.GetGroupByID(groupID)
	if err != nil {
		return nil, err
	}
	// Authorization: all members can see the payments, only the owner can settle the group
	if !group.IsMember(requesterID) {
		return nil, ErrNotAuthorized
	}
	transactions := model.ProduceTransactionsFromBalance(group.CalculateBalance())
	// transactions only contain user IDs, add the user data for display
	users := groupUsers(group)
	for i := range transactions {
		transactions[i].Debtor = users[transactions[i].Debtor.ID]
		transactions[i].Creditor = users[transactions[i].Creditor.ID]
	}
	return converter.ToTransactionDTOs(transactions), nil
}

// groupUsers returns all users of the group, including users who only appear in bills (e.g. former members)
func groupUsers(group model.Group) map[uuid.UUID]model.User {
	users := make(map[uuid.UUID]model.User)
	for _, bill := range group.Bills {
		users[bill.Owner.ID] = bill.Owner
		for _, item := range bill.Items {
			for _, contributor := range item.Contributors {
				users[contributor.ID] = contributor
			}
		}
	}
	for _, member := range group.Members {
		users[member.ID] = member
	}
	return users
}

// matchesExpected reports whether the transactions are exactly the expected ones
func matchesExpected(transactions []model.Transaction, expected []dto.TransactionInput) bool {
	if len(transactions) != len(expected) {
		return false
	}
	for i, transaction := range transactions {
		if transaction.Debtor.ID != expected[i].DebtorID || transaction.Creditor.ID != expected[i].CreditorID ||
			!model.IsSettled(transaction.Amount-expected[i].Amount) {
			return false
		}
	}
	return true
}

func (g *GroupService) CreateGroupTransaction(requesterID uuid.UUID, groupID uuid.UUID, expected *[]dto.TransactionInput) (dto.GroupTransactionOutput, error) {
	// get group
	group, err := g.groupStorage.GetGroupByID(groupID)
	if err != nil {
		return dto.GroupTransactionOutput{}, err
	}
	// Authorization
	if requesterID != group.Owner.ID {
		return dto.GroupTransactionOutput{}, ErrNotAuthorized
	}
	// create transactions
	transactions := model.ProduceTransactionsFromBalance(group.CalculateBalance())
	// the group must not be settled with other payments than the ones the owner confirmed
	if expected != nil && !matchesExpected(transactions, *expected) {
		return dto.GroupTransactionOutput{}, ErrSettlementChanged
	}
	groupTransaction := model.GroupTransaction{
		ID:           uuid.New(),
		GroupID:      groupID,
		Date:         time.Now(),
		Transactions: transactions,
	}
	// store transactions in db
	groupTransaction, err = g.groupStorage.CreateGroupTransaction(groupTransaction)
	if err != nil {
		return dto.GroupTransactionOutput{}, err
	}

	return converter.ToGroupTransactionDTO(groupTransaction), nil
}

func (g *GroupService) GetAllGroupTransactions(requesterID uuid.UUID, userID uuid.UUID) ([]dto.GroupTransactionOutput, error) {
	// Authorization
	if userID != uuid.Nil && requesterID != userID {
		return nil, ErrNotAuthorized
	}
	// get all group transactions from user
	groupTransactions, err := g.groupStorage.GetAllGroupTransactions(userID)
	if err != nil {
		return nil, err
	}
	// convert transactions
	var groupTransactionsDTO []dto.GroupTransactionOutput
	for _, groupTransaction := range groupTransactions {
		groupTransactionsDTO = append(groupTransactionsDTO, converter.ToGroupTransactionDTO(groupTransaction))
	}

	return groupTransactionsDTO, nil
}
