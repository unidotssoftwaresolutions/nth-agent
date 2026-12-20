package account

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/account/standin"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/teststeps"
)

// AN iOS APP'S TEST, as NthCase's save door and link page take one since M3 round 5:
// the link names the platform after its # (#app=com.example.shop-demo&platform=ios), the save sends "platform": "iOS", and the bundle id goes as the
// simulator gave it, hyphen and all. ANDROID'S LINK NAMES NONE, as every agent's before.

const shopDemo = "com.example.shop-demo"

func anIOSTest(name string) teststeps.Save {
	return teststeps.Save{PackageID: shopDemo, Platform: "iOS", Name: name, Steps: []teststeps.Saved{
		{Order: 1, Number: 3, Kind: "tap", Instruction: "Tap the Gift card code field", Selector: "classchain=**/XCUIElementTypeTextField[`placeholderValue == \"Gift card code\"`]"},
		{Order: 2, Number: 5, Kind: "type", Instruction: "Type a saved login into the Password field", Selector: "accessibility-id=signin_password", Value: "{{secret:Login.password}}"},
		{Order: 3, Number: 7, Kind: "scroll", Instruction: "Scroll down the list", Direction: "down", ScrollContainer: "accessibility-id=shop_list"}}}
}

func TestAnIOSAppsLinkAndSave(t *testing.T) {
	inNoTime(t, func(t *testing.T) {
		s := standin.New()
		s.Apps = append(s.Apps, standin.App{ID: "22222222-2222-4222-8222-222222222222", Name: "Shop Demo", PackageID: shopDemo, Platform: "iOS"})
		a := newAgent(t, s)
		a.says(anIOSTest("Add a tray"), "Nothing is saved yet. Open this link, check that it shows KTRW-4820, and connect NthCase. Then ask again: "+
			"https://nthcase.com/link?code=KTRW-4820#app=com.example.shop-demo&platform=ios")
		time.AfterFunc(7*time.Second, s.Connect)
		a.says(anIOSTest("Add a tray"), `Connected to Acme. Saved "Add a tray": 3 steps. It checks nothing yet, so a run shows only that the app did not crash. Open it: `+standin.Page)

		saves := s.Requests("/api/agent/saved-sessions")
		if len(saves) != 1 {
			t.Fatalf("%d saves", len(saves))
		}
		var sent map[string]any
		if err := json.Unmarshal([]byte(saves[0].Body), &sent); err != nil {
			t.Fatal(err)
		}
		if sent["platform"] != "iOS" || sent["packageId"] != shopDemo || sent["appId"] != nil || len(sent["steps"].([]any)) != 3 {
			t.Errorf("sent %s", saves[0].Body)
		}
	})
}

// An iOS app the workspace does not have: NthCase's own words, and its link to add it names the platform. Its Android app of the same id is
// not taken for it.
func TestAnIOSAppTheWorkspaceHasNot(t *testing.T) {
	inNoTime(t, func(t *testing.T) {
		s := standin.New()
		s.Apps = []standin.App{{ID: "11111111-1111-4111-8111-111111111111", Name: "Shop Demo", PackageID: shopDemo, Platform: "Android"}}
		a := newAgent(t, s)
		a.save(anIOSTest("x"), "")
		s.Connect()
		a.refuses(anIOSTest("x"), "Connected to Acme. com.example.shop-demo for iOS is not in Acme yet. Add it here, then ask again: "+
			"https://nthcase.com/add-app?workspace=33333333-3333-4333-8333-333333333333#app=com.example.shop-demo&platform=ios")
	})
}

// What follows a link's # for each platform.
func TestALinkNamesThePlatformOnlyWhereItMustSay(t *testing.T) {
	for _, c := range []struct{ platform, want string }{
		{"Android", "app=com.example.shop"},
		{"", "app=com.example.shop"},
		{"iOS", "app=com.example.shop&platform=ios"},
	} {
		if got := appOf(teststeps.Save{PackageID: shop, Platform: c.platform}); got != c.want {
			t.Errorf("%q: %s", c.platform, got)
		}
	}
	if got := appOf(teststeps.Save{PackageID: "com.example.a b&c", Platform: "iOS"}); !strings.HasPrefix(got, "app=com.example.a+b%26c&") {
		t.Errorf("not escaped: %s", got)
	}
}
