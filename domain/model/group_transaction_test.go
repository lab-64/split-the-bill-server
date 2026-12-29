package model

import (
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"testing"
)

var (
	TestBalance = map[uuid.UUID]float64{
		uuid.New(): 0,
		uuid.New(): 20,
		uuid.New(): 10,
		uuid.New(): -10,
		uuid.New(): -13,
		uuid.New(): -7,
		uuid.New(): 2,
		uuid.New(): 8,
		uuid.New(): -10,
	}

	TestBalance2 = map[uuid.UUID]float64{
		uuid.New(): 20,
		uuid.New(): -10,
		uuid.New(): -13,
		uuid.New(): -7,
		uuid.New(): 2,
		uuid.New(): 8,
	}

	TestBalance3 = map[uuid.UUID]float64{
		uuid.New(): 13.2,
		uuid.New(): 10.8,
		uuid.New(): -114.1,
		uuid.New(): 90.1,
		uuid.New(): -5.2,
		uuid.New(): 13.21,
		uuid.New(): -65.21,
		uuid.New(): 16.1,
		uuid.New(): 54.21,
		uuid.New(): 31.12,
		uuid.New(): -45.1,
		uuid.New(): -31.25,
		uuid.New(): -6.56,
		uuid.New(): -4.12,
		uuid.New(): -67.21,
		uuid.New(): 110.01,
	}

	TestEmptyBalance = map[uuid.UUID]float64{
		uuid.New(): 0,
		uuid.New(): 0,
		uuid.New(): 0,
	}
)

func TestSplitGroupBalance(t *testing.T) {

	tests := []struct {
		name    string
		balance map[uuid.UUID]float64
	}{
		{
			name:    "Success",
			balance: TestBalance,
		},
		{
			name:    "Success Empty Balance",
			balance: TestEmptyBalance,
		},
		{
			name:    "Success 2",
			balance: TestBalance2,
		},
		{
			name:    "Success 3 - Big Group",
			balance: TestBalance3,
		},
	}

	for _, testcase := range tests {
		t.Run(testcase.name, func(t *testing.T) {
			splits := ProduceTransactionsFromBalance(testcase.balance)
			inputBalance := testcase.balance
			for _, splitEntry := range splits {
				inputBalance[splitEntry.Debtor.ID] += splitEntry.Amount
				inputBalance[splitEntry.Creditor.ID] -= splitEntry.Amount
				// check if no split contains a value of 0
				assert.NotEqualf(t, 0.0, splitEntry.Amount, "Split must not contain a value of 0")
			}
			// check if balance of all users is 0 => all debts are paid
			for _, balance := range TestBalance {
				assert.Equalf(t, 0.0, balance, "Balance must be 0")
			}
		})
	}
}

func TestSplitGroupBalance_FloatResidue(t *testing.T) {
	owner, a, b := uuid.New(), uuid.New(), uuid.New()
	// 10 split between three people leaves floating point residue
	bill := Bill{Owner: User{ID: owner}, Items: []Item{{Price: 10, Contributors: []User{{ID: owner}, {ID: a}, {ID: b}}}}}
	splits := ProduceTransactionsFromBalance(bill.CalculateBalance())
	assert.Equalf(t, 2, len(splits), "Expected exactly one transaction per debtor")
	for _, split := range splits {
		assert.Equalf(t, owner, split.Creditor.ID, "Owner must be the creditor")
		assert.InDeltaf(t, 10.0/3, split.Amount, 0.0001, "Wrong amount")
	}

	// residues alone must not produce transactions
	splits = ProduceTransactionsFromBalance(map[uuid.UUID]float64{a: 1e-15, b: -1e-15})
	assert.Equalf(t, 0, len(splits), "Residue must not produce transactions")
}

func TestSplitGroupBalance_Deterministic(t *testing.T) {
	// equal amounts: the pairing of debtors and creditors depends on the order, it must be the same in every run
	balance := map[uuid.UUID]float64{}
	for i := 0; i < 4; i++ {
		balance[uuid.New()] = 10
		balance[uuid.New()] = -10
	}
	balance[uuid.New()] = 7
	balance[uuid.New()] = -3.5
	balance[uuid.New()] = -3.5
	expected := ProduceTransactionsFromBalance(balance)
	for run := 0; run < 50; run++ {
		splits := ProduceTransactionsFromBalance(balance)
		assert.Equal(t, len(expected), len(splits))
		for i := range splits {
			assert.Equal(t, expected[i].Debtor.ID, splits[i].Debtor.ID, "Debtor differs in run %d", run)
			assert.Equal(t, expected[i].Creditor.ID, splits[i].Creditor.ID, "Creditor differs in run %d", run)
			assert.Equal(t, expected[i].Amount, splits[i].Amount, "Amount differs in run %d", run)
		}
	}
}
