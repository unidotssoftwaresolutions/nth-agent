package drive

import (
	"context"
	"errors"
	"image"
	"io/fs"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/screen"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/sessionlog"
)

// ── THE SEAM BETWEEN THE TOOLS AND A PLATFORM ────────────────────────────────────────────────────────────────────────
//
// A Driver is one platform: how its devices are found, read and touched, and what this platform calls things. A Desk knows a platform through it
// alone. There are two: Android over adb (android.go and the files that begin with android_), and iOS, which is a Mac's simulators and the iPhones on
// its cable (simulator/).
//
// WHAT IS NOT A DRIVER'S, so that no platform can do it differently: which device a call means and the claim on it, its release after five
// minutes, the time one answer has, the rule that an id is never touched from memory, read-only, secrets, the session log and its step
// numbers, test_steps and save_test. A DRIVER NEVER SEES A SECRET AS ONE and need not hide any: what it gives is masked by the Desk.

// Driver is one platform.
type Driver interface {
	// Platform is its name, as a person reads it and as NthCase takes it: "Android".
	Platform() string
	// Words is what this platform calls the things the shared sentences speak of. A platform may have devices of more than one kind: id is the
	// one a sentence is about, "" when it is about none, or about several of different kinds.
	Words(id string) Words

	// Devices is who is here, and what each one is. An error is one the person can act on, in words (Sayf).
	Devices(ctx context.Context) (inventory.Outcome, error)
	// StillHere is the one quick question before each action: whether a device found by Devices may still be used. ErrAway is one that is away for
	// now and will be the same when it is back: it is not let go.
	StillHere(ctx context.Context, id string) (bool, error)
	// Unusable is the whole line about a device that cannot be used as it is, with the one thing to do about it. waits says whether it can
	// be used once that is done.
	Unusable(u inventory.Unusable) (line string, waits bool)
	// Owns says whether id has the shape this platform's ids have and no other's.
	Owns(id string) bool
	// IDOf is the id an AI tool is given for the device a person or an AI tool calls name, which may be that id or the device's own. WHERE A DEVICE'S OWN
	// SAYS WHOSE IT IS, it is one of ours (ids.go), and every id that comes from this driver or is given to it is that one.
	IDOf(name string) string
	// Hide is text with the id an AI tool is given wherever the own one of a device stood that was found here.
	Hide(text string) string
	// Logged is a device as the session log keeps it.
	Logged(o inventory.Offerable) sessionlog.Device
	// Open gives the hands and eyes for one device. It asks the device nothing.
	Open(o inventory.Offerable) Device

	// IsApp says whether app has the shape of an app's id. Only an id that has it is given to a Device.
	IsApp(app string) bool
	// Installable says why the app at path, which may be any path the AI tool gave, cannot be installed on the device id, in words (Sayf). When it can be,
	// it gives the file that changes whenever the app is built again, so that an install of an older build is never taken for this one.
	Installable(id, path string) (fs.FileInfo, error)
	// Untypable is the first character of a text this platform has no key for, 0 when it can type them all.
	Untypable(text string) rune
	// Explain is an error of this driver's about the device name, in words (Sayf), or ErrGone; nil when it knows nothing better than the
	// error itself.
	Explain(name string, err error) error
}

// Words is what a platform calls things.
type Words struct {
	AppID    string // what an app's id is called: "package name"
	Program  string // the program its devices are reached through: "adb"
	NoDevice string // what to do when no device is found at all
	NotFound string // what to do when the one device this AI tool was set up for is not
	// Late is what is said of a device that answered too late, with %s for its name; Held, of one another program holds, with %s for its
	// name and then for the command that may hold it. "" keeps the sentences every platform had first.
	Late, Held string
	// Away is said of a device that is away for now (ErrAway), with %s for its name. Installing, of an app that is still being installed, with %s
	// for the app and then for the device; Quiet, of an app that runs and logged nothing, with %s for the app and then for the device. "" keeps the
	// sentence every platform had first.
	Away, Installing, Quiet string
	// Saved is said once, after the first test of an app on this platform's device is saved: what NthCase needs to run it that this agent does
	// not send. "" says nothing.
	Saved string
	Kind
}

// Kind is what a platform's devices are, in the sentences every platform shares.
type Kind struct {
	Noun     string // "phone"
	Emulated string // what one that is no real device is called: "emulator"
	Real     string // what a real one is called, where that has to be said: beside the others in a list
	Here     string // what it is while it can be used: "attached"
	List     string // how the AI tool asks for them again: "devices"
	Unheard  string // what to do when neither the device nor Program answers
	Back     string // what the person does when it is gone
	Restart  string // what the person does when it answers no more
}

// Phones is the Kind of a platform whose devices are phones on this computer's cable.
var Phones = Kind{Noun: "phone", Emulated: "emulator", Here: "attached", List: "devices", Unheard: "Check its cable", Back: "check the cable",
	Restart: "restart the phone"}

// Device is one device in use. Its calls come one at a time, Install excepted.
//
// AN ANSWER THAT DOES NOT COME ends with context.DeadlineExceeded after AnswerWithin, which is each answer's own and the same for every platform
// (look.go says why). The Desk puts it in words. A device that answered and refused is Refused.
type Device interface {
	// Glimpse is what `devices` tells of it: whether it is off or locked, and its size. It comes with an error too, as far as it was read.
	Glimpse(ctx context.Context) (*Look, error)
	// See is the device as it is now, read as far as need says.
	See(ctx context.Context, need Need) (*Look, error)
	// Do does act and looks at what came of it. before is the last look, nil when there was none; elements asks for the elements afterwards.
	// did is true once the act was done, also when the look after it failed.
	Do(ctx context.Context, before *Look, act Act, elements bool) (after *Look, did bool, err error)
	// Picture is a picture of the screen l saw. proven says that it shows the very screen l's elements were read from, so that what must be
	// painted over is where they say. again asks for another one, after the first was not proven: nil when none could be.
	Picture(ctx context.Context, l *Look, again bool) (img image.Image, proven bool, err error)

	// InFront is what stands in front of the app and is not it, such as a question of the system's, and its title, both "" when nothing does.
	// what is a sentence without its full stop, read from the platform's own names and never from words on the screen.
	InFront(l *Look) (what, title string)
	// KeyboardOpen says whether somebody may be typing.
	KeyboardOpen(ctx context.Context) bool

	// Apps is every app that has an icon or that the person installed.
	Apps(ctx context.Context) ([]App, error)
	// HasIcon says whether app can be opened as its icon does. What it finds may be remembered until AppsChanged.
	HasIcon(ctx context.Context, app string) (bool, error)
	AppsChanged()
	// Log is the newest lines of app's log, at least most of them when there are as many; of one that is not running, those of its last crash.
	Log(ctx context.Context, app string, onlyErrors bool, most int) (lines []string, running bool, err error)
	// Crashed says how app died since then, "" when it did not.
	Crashed(ctx context.Context, app string, since time.Time) string

	// Install installs the file at path, over an older one if there is one. It may take minutes, and runs beside any other call.
	Install(ctx context.Context, path string) error
	Uninstall(ctx context.Context, app string) error
	ClearData(ctx context.Context, app string) error

	// Notice is something the driver itself did to the device that the AI tool does not know of, until an answer told it; nil when there is
	// nothing to tell.
	Notice() *Notice

	// Close ends what is under way. The device is another's after it.
	Close()
}

// Notice is what a driver did to a device, told once.
type Notice struct {
	What string // in a sentence
	App  string // the one app that may be what the person meant, and still runs; "" when there is none, or several
}

// Need is how much of the screen a look must hold.
type Need int

const (
	NeedsNothing  Need = iota
	NeedsFacts         // whether it can be touched, and which app is in front
	NeedsElements      // and what is on it
	NeedsPicture       // and the picture of it, which Picture then gives
	NeedsAnew          // the elements read from the device now, whatever is known of them
)

// Look is a device as it was at one moment.
type Look struct {
	At       time.Time
	Off      bool // the screen is off
	Locked   bool // behind its code
	Scale    screen.Scale
	App      string // the app in front
	Activity string // which of its screens, when the platform names them
	Owner    string // the app the window in front belongs to, which the elements may say otherwise
	// Question is a question of the system's own that stands in front of the app, as the platform tells it: by the process that owns such
	// questions, or by what only a panel of the system's own is made of, never by its words. One that is told by its own app
	// (teststeps.AsksPermission) leaves it false.
	Question bool
	// Asks says whether the app in front is the one the platform asks for permissions with; nil when the platform does not say, and then the app's name does.
	Asks *bool
	// Panel says that the question is such a panel, which is shown over the app after something was done in it, as one that offers to keep a
	// password. The answer that ends it says so.
	Panel bool
	Tree  *screen.Tree
	Why   error // why there is no Tree, when it was asked for and could not be read

	// Over says which window came in front of which app while this look was made, in words that go on a sentence: a touch that was meant for the screen
	// before it is not made. "" when none did.
	Over string

	Shown  string // a mark of the picture on the screen, the same for the same picture; "" when none was taken
	Proof  string // the same, when equal marks prove equal screens
	Moving bool   // the picture never held still

	Own any // the driver's own; nothing else reads it
}

// Why a screen has no tree.
var (
	ErrMoving = errors.New("its screen never stops moving")
	ErrTaken  = errors.New("something else on this computer is reading its screen, an Appium test perhaps")
	ErrBlank  = errors.New("it gave no description of its screen")
)

// ErrGone is a device that is no longer attached.
var ErrGone = errors.New("it is no longer attached")

// ErrAway is a device that is away for now, as one whose cable is out: what it was doing goes on when it is back.
var ErrAway = errors.New("it is away for now")

// ErrLocked is a device that is locked behind its code, so that nothing could be begun on it.
var ErrLocked = errors.New("it is locked behind its code")

// Refused is an action the device did not do, with what it said.
type Refused struct{ Said string }

func (e Refused) Error() string { return e.Said }

// Sayf is an error in the words the AI tool is given, as they are: what is wrong, and what to do next.
func Sayf(format string, a ...any) error { return sayf(format, a...) }

// Deed is a kind of act.
type Deed int

const (
	DeedTap       Deed = iota + 1 // at X,Y
	DeedLongPress                 // at X,Y
	DeedSwipe                     // a finger from X,Y to ToX,ToY, slow enough that nothing glides on after it
	DeedType                      // Text, into the field that has the focus
	DeedKey                       // press Button
	DeedWake                      // turn the screen on, and let a lock that needs no code go; never try a code
	DeedOpenApp                   // open App as its icon does, after HasIcon said it has one
	DeedStopApp                   // close App and all it does
)

// Act is one thing to do on a device. Places are in its own pixels.
type Act struct {
	Deed           Deed
	X, Y, ToX, ToY int
	Text           string
	Erase          int    // of typing: how many characters to delete from the end of the field first
	Enter          bool   // of typing: press enter afterwards
	Button         string // "back", "home", "recents" or "enter"
	App            string
}

// App is an app on a device.
type App struct {
	ID        string
	Icon      bool   // it can be opened
	Installed bool   // the person installed it; else it came with the device
	Name      string // as a person knows it, when the platform says so
}
