package router

import (
	"html/template"
	"net/url"
	"os"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

// Invitation links (https://<host>/join/<invitation id>) open the app if it is installed (Android App Links, iOS Universal Links).
// Otherwise, e.g. for old app versions without link support, the join page shows the invitation code to join manually.
const (
	appLinkHost        = "splitit.lab64.eu" // the host the apps accept links from
	androidPackageName = "eu.lab64.split_the_bill"
	iosBundleID        = "eu.lab64.splitTheBill"
	playStoreURL       = "https://play.google.com/store/apps/details?id=" + androidPackageName
	joinPagePath       = "presentation/pages/join.html"
)

type joinPageData struct {
	Code           string
	AndroidOpenURL template.URL
	PlayStoreURL   string
	AppStoreURL    string
}

// joinPage shows the invitation code and how to join. It contains no data of the group, so a forwarded link reveals nothing.
func joinPage(c *fiber.Ctx) error {
	// parsed on each request, so the page does not need to exist when the router is set up (e.g. in tests)
	page, err := template.ParseFiles(joinPagePath)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).SendString("Failed to read the join page")
	}
	data := joinPageData{
		PlayStoreURL: playStoreURL,
		AppStoreURL:  os.Getenv("APP_STORE_URL"),
	}
	status := fiber.StatusNotFound
	if code, err := uuid.Parse(c.Params("code")); err == nil {
		status = fiber.StatusOK
		data.Code = code.String()
		// opens the app on Android also from the browser, without the app Google Play is opened
		data.AndroidOpenURL = template.URL("intent://" + appLinkHost + "/join/" + data.Code +
			"#Intent;scheme=https;package=" + androidPackageName +
			";S.browser_fallback_url=" + url.QueryEscape(playStoreURL) + ";end")
	}
	c.Set(fiber.HeaderContentType, fiber.MIMETextHTMLCharsetUTF8)
	c.Status(status)
	return page.Execute(c.Response().BodyWriter(), data)
}

// appleAppSiteAssociation allows the iOS app to open invitation links. IOS_TEAM_ID is the team ID of the Apple developer account.
func appleAppSiteAssociation(c *fiber.Ctx) error {
	teamID := os.Getenv("IOS_TEAM_ID")
	if teamID == "" {
		return c.SendStatus(fiber.StatusNotFound)
	}
	appID := teamID + "." + iosBundleID
	return c.JSON(fiber.Map{
		"applinks": fiber.Map{
			// "appIDs"/"components" for iOS 13 and newer, "appID"/"paths" for older versions
			"apps": []string{},
			"details": []fiber.Map{{
				"appIDs":     []string{appID},
				"components": []fiber.Map{{"/": "/join/*"}},
				"appID":      appID,
				"paths":      []string{"/join/*"},
			}},
		},
	})
}
