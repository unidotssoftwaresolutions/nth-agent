package drive

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/mcp"
)

// ── AN INSTALL THAT WAITS FOR A TAP (ONE_LINE_ABOUT_INSTALLS) ────────────────────────────────────────────────────────
//
// A phone may ask the person whether an app may be installed, and nothing is heard until they answer. So an install is waited for as long as
// any other answer (AnswerWithin), and then the AI tool is told what to say to them. THE INSTALL GOES ON: the next call for the same file
// waits for that one and gives its result, also when it ended in between, so one file is never installed twice for being asked for twice.

// installWithin bounds one install, from its beginning to its end and not from call to call.
const installWithin = 5 * time.Minute

// installing is one install. err is read once done is closed.
type installing struct {
	serial, path string
	file         fs.FileInfo // as it was: a file built again since is another one
	stop         context.CancelFunc
	done         chan struct{}
	err          error
}

func (in *installing) running() bool {
	select {
	case <-in.done:
		return false
	default:
		return true
	}
}

func (in *installing) of(path string, file fs.FileInfo) bool {
	return in.path == path && in.file.Size() == file.Size() && in.file.ModTime().Equal(file.ModTime())
}

func (d *Desk) install(ctx context.Context, g given) mcp.Answer {
	path := g.text("path")
	return d.on(ctx, g, NeedsNothing, func(ctx context.Context, p *phone, a *deed) (mcp.Answer, error) {
		file, err := p.on.Installable(p.ID, path)
		if err != nil {
			return mcp.Answer{}, err
		}
		var in *installing
		for _, one := range d.installs {
			switch {
			case one.serial != p.ID:
			case one.of(path, file):
				in = one
			case one.running(): // one at a time: the phone is asking about that one
				return mcp.Answer{}, mayAsk(p, one)
			}
		}
		if in == nil {
			in = d.begin(ctx, p, path, file)
		}
		select {
		case <-in.done:
		case <-ctx.Done(): // the AI tool took the call back
			d.drop(in)
			return mcp.Answer{}, ctx.Err()
		case <-time.After(AnswerWithin):
			if err := d.there(ctx, p); err != nil {
				d.drop(in)
				return mcp.Answer{}, err
			}
			return mcp.Answer{}, mayAsk(p, in)
		}
		d.drop(in)
		if errors.Is(in.err, context.DeadlineExceeded) {
			return mcp.Answer{}, sayf("%s was not installed on %s in %d minutes, so the agent stopped waiting. If the phone still asks, tap to allow the install. "+
				"Then call apps, and install it again only if it is not there.", filepath.Base(path), p.Name(), int(installWithin.Minutes()))
		}
		return changed(p, in.err, "Installed "+filepath.Base(path))
	})
}

// InstallableFile is Driver.Installable for a platform whose apps are installed from one file, whose name ends so (".apk").
func InstallableFile(path, ending string) (fs.FileInfo, error) {
	if !filepath.IsAbs(path) {
		return nil, sayf("Give the whole path of the %s file, from the root of the disk.", ending)
	}
	file, err := os.Stat(path)
	if err != nil || !file.Mode().IsRegular() || !strings.EqualFold(filepath.Ext(path), ending) {
		return nil, sayf("There is no %s file at %s on this computer.", ending, clipped(path, 200))
	}
	return file, nil
}

// Clipped is a text cut to at most most characters, with an ellipsis where it was cut.
func Clipped(s string, most int) string { return clipped(s, most) }

// mayAsk is what the AI tool repeats to the person. Whether the phone asks is not known: a big app on a slow cable takes long too.
func mayAsk(p *phone, in *installing) error {
	if words := p.on.Words(p.ID).Installing; words != "" { // a device that asks its person nothing
		return sayf(words, filepath.Base(in.path), p.Name())
	}
	return sayf("%s is not installed on %s yet, and the phone may be asking: look at the phone's screen, and tap to allow the install. Then ask again.",
		filepath.Base(in.path), p.Name())
}

// begin starts an install that outlives the call it was asked in.
func (d *Desk) begin(ctx context.Context, p *phone, path string, file fs.FileInfo) *installing {
	d.installs = slices.DeleteFunc(d.installs, func(one *installing) bool { return one.serial == p.ID && one.path == path }) // of an older file
	ctx, stop := context.WithTimeout(context.WithoutCancel(ctx), installWithin)
	in := &installing{serial: p.ID, path: path, file: file, stop: stop, done: make(chan struct{})}
	d.installs = append(d.installs, in)
	go func() {
		defer close(in.done)
		defer stop()
		in.err = p.dev.Install(ctx, in.path)
	}()
	return in
}

// drop ends an install, waits until it is gone, and forgets it.
func (d *Desk) drop(in *installing) {
	in.stop()
	<-in.done
	d.installs = slices.DeleteFunc(d.installs, func(one *installing) bool { return one == in })
}

// forget drops what ended on p and nobody was told of.
func (d *Desk) forget(p *phone) {
	d.installs = slices.DeleteFunc(d.installs, func(one *installing) bool { return one.serial == p.ID && !one.running() })
}
