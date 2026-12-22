package simulator

import (
	"archive/zip"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/simhelper"
	"howett.net/plist"
)

// ── WHAT AN IPHONE TAKES ─────────────────────────────────────────────────────────────────────────────────────────────
//
// An app that was signed for this one iPhone: an .ipa file, or the .app folder Xcode builds. What it was signed for stands in the profile inside
// it, so an app that iOS would refuse is refused here, before anything is sent, in words that say what to do about it.

const (
	plistMost   = 4 << 20 // an Info.plist and a profile are some KB
	entriesMost = 200000  // files in one .ipa
	readWithin  = 20 * time.Second
)

// signed is what is read of an app for a real iPhone.
type signed struct {
	id           string
	forSimulator bool
	fromTheStore bool   // it carries what only the App Store puts in
	profile      string // a file of its own to read it from, "" when it has none
}

func (d *Driver) fitsAnIPhone(phone simhelper.Phone, given string) (fs.FileInfo, error) {
	name := drive.Clipped(filepath.Base(given), 80)
	if !filepath.IsAbs(given) {
		return nil, drive.Sayf("%s is not a whole path. Give the whole path of the .ipa file or .app folder, from the root of the disk.", drive.Clipped(given, 200))
	}
	info, err := os.Stat(given)
	if err != nil {
		return nil, drive.Sayf("There is nothing at %s on this computer. Give the whole path of the app's .ipa file or .app folder.", drive.Clipped(given, 200))
	}
	scratch, err := os.MkdirTemp("", "nth-agent-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(scratch)
	var app signed
	switch ending := strings.ToLower(filepath.Ext(given)); {
	case ending == ".apk":
		return nil, drive.Sayf("%s is an Android app. Give an .ipa file or .app folder signed for this iPhone.", name)
	case ending == ".ipa" && info.Mode().IsRegular():
		app, err = inAnIPA(given, scratch)
	case ending == ".app" && info.IsDir():
		app, info, err = inAFolder(given)
	default:
		return nil, drive.Sayf("%s is not an .ipa file or .app folder. Give one signed for this iPhone.", name)
	}
	switch {
	case err != nil:
		return nil, drive.Sayf("%s holds no app that can be read. Build it again in Xcode, then give its .ipa file or .app folder.", name)
	case simhelper.IsHelper(app.id):
		return nil, drive.Sayf("%s is the agent's own helper app. %s", name, d.setUp())
	case app.forSimulator:
		return nil, drive.Sayf("%s was built for a simulator, and an iPhone cannot run it. Build it for this iPhone in Xcode, then give that one.", name)
	case app.fromTheStore:
		return nil, drive.Sayf(storeBuild, name)
	case app.profile == "":
		return nil, drive.Sayf("%s is not signed, and an iPhone runs only signed apps. Build it for this iPhone in Xcode, then give that one.", name)
	}
	ctx, done := context.WithTimeout(context.Background(), readWithin)
	defer done()
	profile, err := d.IPhones.Profile(ctx, app.profile)
	if err != nil {
		return nil, drive.Sayf("What %s was signed for could not be read. Build it again in Xcode for this iPhone, then give that one.", name)
	}
	ends, err := time.Parse(time.RFC3339, profile.Expires)
	switch {
	case !profile.AllDevices && len(profile.ProvisionedDevices) == 0:
		return nil, drive.Sayf(storeBuild, name)
	case !profile.AllDevices && !slices.ContainsFunc(profile.ProvisionedDevices, func(udid string) bool { return strings.EqualFold(udid, phone.UDID) }):
		return nil, drive.Sayf("%s was signed for other iPhones and not for this one. Build it in Xcode with this iPhone chosen, then give that one.", name)
	case err == nil && !time.Now().Before(ends):
		return nil, drive.Sayf("The signature of %s ran out on %s. Build it again in Xcode, then give that one.", name, ends.Format("2 January 2006"))
	}
	return info, nil
}

const storeBuild = "%s is a build for the App Store, and an iPhone takes such a build from there alone. Build it for this iPhone in Xcode, then give that one."

// inAFolder reads an .app folder. Its program, which changes with every build, stands for it.
func inAFolder(folder string) (app signed, program fs.FileInfo, err error) {
	if program, app.forSimulator, err = builtFor(folder); err != nil {
		return app, nil, err
	}
	info, err := os.ReadFile(filepath.Join(folder, "Info.plist"))
	if err != nil {
		return app, nil, err
	}
	if app.id, _, err = whatItIs(info); err != nil {
		return app, nil, err
	}
	if _, err := os.Stat(filepath.Join(folder, "SC_Info")); err == nil {
		app.fromTheStore = true
	}
	if file := filepath.Join(folder, simhelper.ProfileName); isAFile(file) {
		app.profile = file
	}
	return app, program, nil
}

func isAFile(file string) bool {
	info, err := os.Stat(file)
	return err == nil && info.Mode().IsRegular()
}

// inAnIPA reads the one app of an .ipa: a zip with Payload/<name>.app in it. Two small files of it are read, and the profile is written into
// scratch under a name of this program's own.
func inAnIPA(file, scratch string) (app signed, err error) {
	in, err := zip.OpenReader(file)
	if err != nil {
		return app, err
	}
	defer in.Close()
	if len(in.File) > entriesMost {
		return app, errors.New("too many files")
	}
	var info, profile *zip.File
	for _, f := range in.File {
		folder, rest, ok := strings.Cut(strings.TrimPrefix(f.Name, "Payload/"), "/")
		if !ok || !strings.HasPrefix(f.Name, "Payload/") || path.Ext(folder) != ".app" {
			continue
		}
		switch {
		case rest == "Info.plist":
			if info != nil {
				return app, errors.New("more than one app")
			}
			info = f
		case rest == simhelper.ProfileName:
			profile = f
		case strings.HasPrefix(rest, "SC_Info/"):
			app.fromTheStore = true
		}
	}
	if info == nil {
		return app, errors.New("no app")
	}
	said, err := smallFile(info)
	if err != nil {
		return app, err
	}
	if app.id, app.forSimulator, err = whatItIs(said); err != nil || profile == nil {
		return app, err
	}
	if said, err = smallFile(profile); err != nil {
		return app, err
	}
	app.profile = filepath.Join(scratch, simhelper.ProfileName)
	return app, os.WriteFile(app.profile, said, 0o600)
}

func smallFile(f *zip.File) ([]byte, error) {
	from, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer from.Close()
	said, err := io.ReadAll(io.LimitReader(from, plistMost+1))
	if err == nil && len(said) > plistMost {
		err = errors.New("too large")
	}
	return said, err
}

// whatItIs reads an Info.plist.
func whatItIs(said []byte) (id string, forSimulator bool, err error) {
	var info struct {
		ID        string   `plist:"CFBundleIdentifier"`
		Platforms []string `plist:"CFBundleSupportedPlatforms"`
	}
	if _, err := plist.Unmarshal(said, &info); err != nil {
		return "", false, err
	}
	return info.ID, slices.Contains(info.Platforms, "iPhoneSimulator"), nil
}
