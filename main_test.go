package main_test

import (
	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"net/http/httptest"
	"split-the-bill-server/domain/service/impl"
	"split-the-bill-server/domain/service/mocks"
	"split-the-bill-server/domain/util"
	"split-the-bill-server/presentation/handler"
	"split-the-bill-server/presentation/middleware"
	"split-the-bill-server/presentation/router"
	"split-the-bill-server/storage/ephemeral"
	"split-the-bill-server/storage/ephemeral/eph_storages"
	"testing"
)

// TestBuild tests whether the fiber client starts correctly.
func TestBuild(t *testing.T) {
	// Test Server Configuration
	app := fiber.New()
	e, err := ephemeral.NewEphemeral()
	require.NoError(t, err)
	v, err := util.NewPasswordValidator()
	require.NoError(t, err)

	//storages
	userStorage := eph_storages.NewUserStorage(e)
	groupStorage := eph_storages.NewGroupStorage(e)
	cookieStorage := eph_storages.NewCookieStorage(e)
	billStorage := eph_storages.NewBillStorage(e)

	//services
	userService := impl.NewUserService(&userStorage, &cookieStorage, &groupStorage, &mocks.MailerMock{})
	groupService := impl.NewGroupService(&groupStorage)
	billService := impl.NewBillService(&billStorage, &groupStorage)

	//handlers
	userHandler := handler.NewUserHandler(&userService, v)
	groupHandler := handler.NewGroupHandler(&groupService)
	billHandler := handler.NewBillHandler(&billService, &groupService)

	// authenticator
	authenticator := middleware.NewAuthenticator(&cookieStorage)

	//routing
	router.SetupRoutes(app, *userHandler, *groupHandler, *billHandler, *authenticator)

	// Create a new http get request on landingpage
	req := httptest.NewRequest("GET", "/", nil)

	// Perform request
	resp, _ := app.Test(req, 100)

	// Testing logs
	t.Log(resp.StatusCode)
	t.Log(resp)
	// Expect HTTP.OK
	assert.Equal(t, 200, resp.StatusCode)

}
