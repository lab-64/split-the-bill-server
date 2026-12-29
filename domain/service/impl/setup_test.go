package impl

import (
	"os"
	"split-the-bill-server/domain/service"
	serviceMocks "split-the-bill-server/domain/service/mocks"
	"split-the-bill-server/storage/mocks"
	"testing"
)

var (
	mailer       = &serviceMocks.MailerMock{Configured: true}
	userService  service.IUserService
	groupService service.IGroupService
	billService  service.IBillService
)

func TestMain(m *testing.M) {
	// setup
	userStorage := mocks.NewUserStorageMock()
	cookieStorage := mocks.NewCookieStorageMock()
	groupStorage := mocks.NewGroupStorageMock()
	userService = NewUserService(&userStorage, &cookieStorage, &groupStorage, mailer)
	groupService = NewGroupService(&groupStorage)
	billStorage := mocks.NewBillStorageMock()
	billService = NewBillService(&billStorage, &groupStorage)

	// Run tests
	exitCode := m.Run()

	// Exit with the same code as the test run
	os.Exit(exitCode)
}
