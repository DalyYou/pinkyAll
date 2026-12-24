package ios

import (
	"context"
	"errors"
	"log/slog"
	"path"
	"sync"
	"time"

	goios "github.com/danielpaulus/go-ios/ios"
	"github.com/danielpaulus/go-ios/ios/instruments"
)

// A remoteAXService session that the phone still holds after Pinky let go
// of it keeps SpringBoard working for it, and the phone slow, until
// axauditd exits (GitHub issue #283). A session ends with the client's
// goodbye (raxSession.Close). One that ended without a goodbye the phone
// confirmed may be left on it: the connection or the tunnel broke under it,
// or within raxByeWait the phone neither answered the NO nor closed the
// connection. Pinky then remembers which axauditd served it (noteOrphan),
// and before it opens the next session on that phone it ends that
// axauditd, if it still runs, through DVT's process control (endOrphan);
// launchd starts a new one for the next client. Without such evidence
// Pinky ends axauditd only when reads find it stuck (axend.go); in one run
// of silent reads the two end it at most once together. The evidence lasts
// as long as Pinky runs.
// docs/notes/ios.md, "Sessions left on the phone", has the reasons.

const (
	// orphanTimeout bounds each exchange with the phone that reading
	// axauditd's pid or ending it makes.
	orphanTimeout = 10 * time.Second
	// orphanSettle is how long endOrphan gives axauditd to exit after the
	// kill before it looks again, and before the new session reaches the
	// axauditd launchd starts then.
	orphanSettle = 300 * time.Millisecond
)

// axauditd is the name of the accessibility daemon behind remoteAXService.
const axauditd = "axauditd"

func isAXAuditd(exe string) bool { return exe != "" && path.Base(exe) == axauditd }

// axLister lists a phone's processes as pid -> executable path.
type axLister func(ctx context.Context, e goios.DeviceEntry) (map[uint64]string, error)

// axProcesses lists the phone's processes through the CoreDevice app
// service, on a connection of its own (Device.processPaths keeps one, but a
// session is dialled from its entry alone). A variable for tests.
var axProcesses axLister = func(ctx context.Context, e goios.DeviceEntry) (map[uint64]string, error) {
	return bounded(ctx, orphanTimeout, func() (map[uint64]string, error) {
		svc := coreDevice(e, appService)
		defer svc.Close()
		out, err := svc.invokeRepeatable(ctx, featureListProcesses, "", nil)
		if err != nil {
			return nil, err
		}
		return readProcesses(out), nil
	})
}

// axKill ends a process on the phone through DVT's process control. A
// variable for tests.
var axKill = func(ctx context.Context, e goios.DeviceEntry, pid uint64) error {
	_, err := bounded(ctx, orphanTimeout, func() (struct{}, error) {
		pc, err := instruments.NewProcessControl(e)
		if err != nil {
			return struct{}{}, err
		}
		defer pc.Close()
		return struct{}{}, pc.KillProcess(pid)
	})
	return err
}

// axauditdPID returns the pid of the phone's axauditd, when exactly one
// runs.
func axauditdPID(ctx context.Context, e goios.DeviceEntry, procs axLister) (int, error) {
	list, err := procs(ctx, e)
	if err != nil {
		return 0, err
	}
	pid := 0
	for p, exe := range list {
		if !isAXAuditd(exe) {
			continue
		}
		if pid != 0 {
			return 0, errors.New("more than one axauditd")
		}
		pid = int(p)
	}
	if pid == 0 {
		return 0, errors.New("no axauditd in the process list")
	}
	return pid, nil
}

// axOrphan is the evidence that a phone may hold a session Pinky left: the
// axauditd that served it, and why the session may be left.
type axOrphan struct {
	pid int
	why string
	at  time.Time
}

// axState holds, by UDID, where a phone's remoteAXService sessions log
// (raxLogTo) and the evidence of a session left on it (noteOrphan).
var axState = struct {
	sync.Mutex
	logs    map[string]*slog.Logger
	orphans map[string]axOrphan
}{logs: map[string]*slog.Logger{}, orphans: map[string]axOrphan{}}

// raxLogTo has the phone udid's remoteAXService sessions log to log: they
// are dialled from an entry, without the device's logger.
func raxLogTo(udid string, log *slog.Logger) {
	if udid == "" || log == nil {
		return
	}
	axState.Lock()
	axState.logs[udid] = log
	axState.Unlock()
}

func raxLog(udid string) *slog.Logger {
	axState.Lock()
	defer axState.Unlock()
	return logTo(axState.logs[udid])
}

// noteOrphan remembers that the phone udid may hold a session Pinky left,
// served by the axauditd with pid. Without the pid nothing would tell that
// axauditd from a later one, so nothing is kept.
func noteOrphan(udid string, pid int, why string, log *slog.Logger) {
	if udid == "" {
		return
	}
	log = logTo(log)
	if pid <= 0 {
		log.Info("iphone: remoteAXService session may be left on the phone; axauditd's pid is unknown, so Pinky leaves it", "device", udid, "why", why)
		return
	}
	axState.Lock()
	axState.orphans[udid] = axOrphan{pid: pid, why: why, at: time.Now()}
	axState.Unlock()
	log.Info("iphone: remoteAXService session may be left on the phone", "device", udid, "axauditd", pid, "why", why)
}

// endAXAuditd ends the axauditd with pid and looks again orphanSettle
// later: runs says it still runs, unchecked why that is not known.
func endAXAuditd(ctx context.Context, e goios.DeviceEntry, pid int) (runs bool, unchecked, err error) {
	if err := axKill(ctx, e, uint64(pid)); err != nil {
		return false, nil, err
	}
	t := time.NewTimer(orphanSettle)
	select {
	case <-t.C:
	case <-ctx.Done():
		t.Stop()
	}
	after, err := axProcesses(ctx, e)
	if err != nil {
		return false, err, nil
	}
	return isAXAuditd(after[uint64(pid)]), nil, nil
}

// hasOrphan reports whether there is evidence for the phone udid.
func hasOrphan(udid string) bool {
	axState.Lock()
	defer axState.Unlock()
	_, ok := axState.orphans[udid]
	return ok
}

// takeOrphan returns and forgets the evidence for the phone udid.
func takeOrphan(udid string) (axOrphan, bool) {
	axState.Lock()
	defer axState.Unlock()
	o, ok := axState.orphans[udid]
	delete(axState.orphans, udid)
	return o, ok
}

// endOrphan ends the axauditd that may hold a session Pinky left on the
// phone (noteOrphan) when a fresh process list shows it still runs under
// that pid, before a new session opens. It acts on each piece of evidence
// once, and never without one. What fails is logged, and the new session
// goes ahead. While reads find the daemon silent it takes the run's one
// attempt to end it (axStuck.claimOrphan); a run that had its attempt
// leaves the evidence for the first session after an answered read.
func endOrphan(ctx context.Context, e goios.DeviceEntry, log *slog.Logger) {
	udid := e.Properties.SerialNumber
	if udid == "" {
		return
	}
	if !hasOrphan(udid) {
		return
	}
	log = logTo(log)
	var sent, ended bool
	if v, ok := stuckRuns.Load(udid); ok {
		run := v.(*axStuck)
		try, ok := run.claimOrphan(time.Now())
		if !ok {
			log.Info("iphone: not ending axauditd again for a session left on the phone: no screen read was answered since Pinky last ended it", "device", udid)
			return
		}
		if try != nil {
			defer func() { run.finish(try, sent, ended, true, time.Now()) }()
		}
	}
	o, ok := takeOrphan(udid)
	if !ok {
		return
	}
	attrs := []any{"device", udid, "axauditd", o.pid, "why", o.why, "since", time.Since(o.at).Round(time.Second)}
	procs, err := axProcesses(ctx, e)
	if err != nil {
		log.Warn("iphone: could not look for the axauditd holding a session left on the phone", append(attrs, "err", err)...)
		return
	}
	if exe := procs[uint64(o.pid)]; !isAXAuditd(exe) {
		log.Info("iphone: the axauditd holding a session left on the phone is gone", append(attrs, "now", exe)...)
		return
	}
	sent = true
	runs, unchecked, err := endAXAuditd(ctx, e, o.pid)
	ended = err == nil && !runs
	switch {
	case err != nil:
		log.Warn("iphone: could not end the axauditd holding a session left on the phone", append(attrs, "err", err)...)
	case unchecked != nil:
		log.Info("iphone: ended the axauditd holding a session left on the phone", append(attrs, "unchecked", unchecked)...)
	case runs:
		log.Warn("iphone: the axauditd holding a session left on the phone still runs after Pinky ended it", attrs...)
	default:
		log.Info("iphone: ended the axauditd holding a session left on the phone", attrs...)
	}
}
