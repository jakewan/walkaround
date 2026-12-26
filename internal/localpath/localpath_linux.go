package localpath

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

const (
	// maxLinks is the kernel's own limit on links in one lookup.
	maxLinks = 40
	// readSize is how much is read at a time.
	readSize = 32 << 10
	// maxMountList bounds the mount list, which has no size to check first.
	maxMountList = 16 << 20
)

// Held is something found at a path, held so that every later question is about
// that very thing.
type Held struct {
	// place is what was found, and walk is how it was reached, so that a link can
	// be followed from where it was read.
	place
	walk *walk
}

// proc is the kernel's own view of this process.
type proc struct {
	self int
	fds  int
}

// place is a part of the path that has been reached, and its name with every
// link resolved.
type place struct {
	fd   int
	name string
	stat unix.Statx_t
	// borrowed is for one that something else will close, or that was never
	// opened.
	borrowed bool
}

type walk struct {
	proc   *proc
	mounts []mount
	hooks  hooks
	// held runs from the root to the part reached, so ".." goes back to a
	// folder already checked rather than looking one up.
	held []place
	// links counts those followed, which maxLinks bounds.
	links int
	// fence is the folder that nothing past it may lead out of, if there is one.
	fence *fence
	// stopAtLink leaves a link in the last part of the path unfollowed.
	stopAtLink bool
}

// fence is a folder that links must stay in, and the way that was taken to it.
// Going back by that way needs no lookup, so nothing else outside is touched.
type fence struct {
	// folder is held from when it is reached, and is borrowed by every walk.
	folder  place
	reached bool
	// passed has the full name of every folder and link on the way, with the text
	// each link holds.
	passed map[string]string
}

func (f *fence) holds(name string) bool {
	return isWithin(name, f.folder.name)
}

// isWithin reports whether name is folder or something in it.
func isWithin(name, folder string) bool {
	return name == folder || strings.HasPrefix(name, strings.TrimSuffix(folder, "/")+"/")
}

// hooks let a test change the machine at a moment a real change could fall.
type hooks struct {
	afterList   func()
	beforeLook  func(place string)
	beforeCross func(place string)
	beforeAsk   func(place string)
}

// lookup is what to hold, and how.
type lookup struct {
	path string
	// within is the path itself or a folder above it, written the same way, that
	// nothing past it may lead out of. It is empty where anywhere will do.
	within     string
	stopAtLink bool
}

func hold(ctx context.Context, path string) (*Held, error) {
	return holdWith(ctx, lookup{path: path}, hooks{})
}

func holdName(ctx context.Context, path, within string) (*Held, error) {
	return holdWith(ctx, lookup{path: path, within: within, stopAtLink: true}, hooks{})
}

func holdWith(ctx context.Context, l lookup, h hooks) (*Held, error) {
	if !strings.HasPrefix(l.path, "/") || l.within != "" && !isWithin(l.path, l.within) {
		return nil, ErrUnexpected
	}
	w, err := start(h)
	if err != nil {
		return nil, err
	}
	if err = w.look(ctx, l); err != nil {
		w.close()
		return nil, err
	}
	return &Held{place: w.at(), walk: w}, nil
}

func (w *walk) look(ctx context.Context, l lookup) error {
	path := l.path
	if l.within != "" {
		w.fence = &fence{passed: map[string]string{}}
		if rest := strings.TrimPrefix(path, l.within); rest != "" {
			if err := w.to(ctx, l.within); err != nil {
				return err
			}
			w.enclose()
			path = strings.TrimPrefix(rest, "/")
		}
	}
	w.stopAtLink = l.stopAtLink
	if err := w.to(ctx, path); err != nil {
		return err
	}
	if kindOf(w.at().stat) != KindLink {
		w.enclose()
	}
	return nil
}

// enclose puts up the fence at the place reached, unless it is up already.
func (w *walk) enclose() {
	if w.fence == nil || w.fence.reached {
		return
	}
	last := len(w.held) - 1
	w.fence.folder, w.fence.reached = w.held[last], true
	w.fence.folder.borrowed = true
	w.held[last].borrowed = true
}

// start begins a walk at the root.
func start(h hooks) (*walk, error) {
	root, err := openat(unix.AT_FDCWD, "/", unix.O_PATH, 0)
	if err != nil {
		return nil, err
	}
	p, err := openProc(root)
	if err != nil {
		closeFD(root)
		return nil, err
	}
	w := &walk{proc: p, hooks: h, held: []place{{fd: root, name: "/"}}}
	if err = w.confirmRoot(); err != nil {
		w.close()
		return nil, err
	}
	return w, nil
}

func (w *walk) confirmRoot() error {
	var err error
	if w.mounts, err = w.proc.mounts(); err != nil {
		return err
	}
	if w.hooks.afterList != nil {
		w.hooks.afterList()
	}
	// Everything not on a mount of its own is taken to be on this one.
	root := w.held[0].fd
	if err = w.proc.confirm(w.mounts, "/", root); err != nil {
		return err
	}
	w.held[0].stat, err = w.ask(root, "/")
	return err
}

func (w *walk) close() {
	w.release(0)
	if w.fence != nil && w.fence.reached {
		closeFD(w.fence.folder.fd)
	}
	w.proc.close()
}

// to walks path one part at a time, from the root where it starts with a slash
// and otherwise from the place reached.
func (w *walk) to(ctx context.Context, path string) error {
	if strings.HasPrefix(path, "/") {
		w.release(1)
	}
	parts := strings.Split(path, "/")
	for len(parts) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		part := parts[0]
		parts = parts[1:]
		if kindOf(w.at().stat) != KindDirectory {
			return ErrMissing
		}
		if part == "" {
			continue
		}
		if (part == "." || part == "..") && !w.outside() {
			// The kernel asks this of every other part as it opens it.
			if err := mayExecute(w.at().fd); err != nil {
				return err
			}
		}
		switch part {
		case ".":
			continue
		case "..":
			if len(w.held) > 1 {
				w.release(len(w.held) - 1)
			}
			continue
		}
		target, err := w.enter(part, w.stopAtLink && len(parts) == 0)
		if err != nil {
			return err
		}
		if target == "" {
			continue
		}
		if w.links++; w.links > maxLinks {
			return ErrLinks
		}
		if strings.HasPrefix(target, "/") {
			w.release(1)
		}
		parts = append(strings.Split(target, "/"), parts...)
	}
	if w.outside() {
		return ErrLeaves
	}
	return nil
}

// outside reports whether the walk is past its fence.
func (w *walk) outside() bool {
	return w.fence != nil && w.fence.reached && !w.fence.holds(w.at().name)
}

// enter goes on to name, or returns the text of a link there for the walk to
// follow. With stopAtLink it goes on to the link itself.
func (w *walk) enter(name string, stopAtLink bool) (string, error) {
	full := w.fullName(name)
	if w.outside() {
		return w.back(full)
	}
	next, err := w.step(name)
	if err != nil {
		return "", err
	}
	if kindOf(next.stat) != KindLink || stopAtLink {
		w.held = append(w.held, next)
		w.pass(full, "")
		return "", nil
	}
	target, err := readLink(next.fd)
	closeFD(next.fd)
	if err != nil {
		return "", err
	}
	w.pass(full, target)
	return target, nil
}

// pass notes a folder, or a link and its text, on the way to a fence.
func (w *walk) pass(full, target string) {
	if w.fence != nil && !w.fence.reached {
		w.fence.passed[full] = target
	}
}

// back goes on from outside the fence without looking anything up, which it can
// only by the way that was taken to it.
func (w *walk) back(full string) (string, error) {
	if full == w.fence.folder.name {
		w.held = append(w.held, w.fence.folder)
		return "", nil
	}
	target, known := w.fence.passed[full]
	if !known {
		return "", ErrLeaves
	}
	if target == "" {
		w.held = append(w.held, place{fd: -1, name: full, stat: unix.Statx_t{Mode: unix.S_IFDIR}, borrowed: true})
	}
	return target, nil
}

func (w *walk) fullName(name string) string {
	return strings.TrimSuffix(w.at().name, "/") + "/" + name
}

func (w *walk) at() place { return w.held[len(w.held)-1] }

// release lets go of every place from index on.
func (w *walk) release(index int) {
	for _, p := range w.held[index:] {
		if !p.borrowed {
			closeFD(p.fd)
		}
	}
	w.held = w.held[:index]
}

// step reaches name from the place already held. It never passes O_DIRECTORY,
// which would set off an automatic mount that O_PATH alone leaves waiting.
func (w *walk) step(name string) (place, error) {
	from := w.at()
	full := w.fullName(name)
	if w.hooks.beforeLook != nil {
		w.hooks.beforeLook(full)
	}
	listed := mountsAt(w.mounts, full)
	if !allLocal(listed) {
		return place{}, ErrNotLocal
	}
	const flags = unix.O_PATH | unix.O_NOFOLLOW
	const resolve = unix.RESOLVE_NO_MAGICLINKS
	crossed := false
	fd, err := openat(from.fd, name, flags, resolve|unix.RESOLVE_NO_XDEV)
	if errors.Is(err, errOtherMount) {
		if len(listed) == 0 {
			// Mounted since the list was read.
			return place{}, ErrNotLocal
		}
		if w.hooks.beforeCross != nil {
			w.hooks.beforeCross(full)
		}
		crossed = true
		fd, err = openat(from.fd, name, flags, resolve)
	}
	if err != nil {
		return place{}, err
	}
	if crossed {
		if err = w.confirmCrossing(full, fd); err != nil {
			closeFD(fd)
			return place{}, err
		}
	}
	stat, err := w.ask(fd, full)
	if err != nil {
		closeFD(fd)
		return place{}, err
	}
	return place{fd: fd, name: full, stat: stat}, nil
}

// ask gets what the walk needs to know from the filesystem itself, which on a
// network share can mean its server. So a mount is confirmed before this.
func (w *walk) ask(fd int, full string) (unix.Statx_t, error) {
	if w.hooks.beforeAsk != nil {
		w.hooks.beforeAsk(full)
	}
	return statOf(fd)
}

// confirmCrossing checks the mount just reached against a new list, because the kernel
// gives a mount the number of one that has gone. While the mount is held, its
// number can't pass to another.
func (w *walk) confirmCrossing(full string, fd int) error {
	mounts, err := w.proc.mounts()
	if err != nil {
		return err
	}
	return w.proc.confirm(mounts, full, fd)
}

// Close lets go of it.
func (h *Held) Close() { h.walk.close() }

// Target is the text a link holds.
func (h *Held) Target() (string, error) {
	if h.Kind() != KindLink {
		return "", ErrUnexpected
	}
	target, err := readLink(h.fd)
	if err != nil {
		return "", unanswered(err)
	}
	return target, nil
}

// Follow holds what a link leads to in place of the link. After an error there
// is nothing left to do but close it.
func (h *Held) Follow(ctx context.Context) error {
	target, err := h.Target()
	if err != nil {
		return err
	}
	w := h.walk
	w.pass(h.name, target)
	if w.links++; w.links > maxLinks {
		return ErrLinks
	}
	w.stopAtLink = false
	w.release(len(w.held) - 1)
	if err = w.to(ctx, target); err != nil {
		return err
	}
	w.enclose()
	h.place = w.at()
	return nil
}

// Kind says what it is.
func (h *Held) Kind() Kind { return kindOf(h.stat) }

// Mode is its permissions, with the set-user, set-group and sticky bits.
func (h *Held) Mode() uint32 { return uint32(h.stat.Mode) &^ unix.S_IFMT }

// Executable reports whether this user may run it.
func (h *Held) Executable() (bool, error) {
	err := mayExecute(h.fd)
	if errors.Is(err, ErrDenied) {
		return false, nil
	}
	return err == nil, err
}

// mayExecute asks for the permission that lets this user run a file or search a
// folder, which is one and the same.
func mayExecute(fd int) error {
	err := retry(func() error {
		return unix.Faccessat2(fd, "", unix.X_OK, unix.AT_EMPTY_PATH|unix.AT_EACCESS)
	})
	if err != nil {
		return unanswered(explain(err))
	}
	return nil
}

// Empty reports whether a directory has nothing in it.
func (h *Held) Empty() (bool, error) {
	empty := true
	err := list(h.fd, func([]string) bool {
		empty = false
		return false
	})
	return empty, err
}

// list hands over the names in a folder, some at a time, for as long as more
// returns true. The folder's entries for itself and its parent are left out.
func list(folder int, more func([]string) bool) error {
	fd, err := openat(folder, ".", unix.O_RDONLY|unix.O_DIRECTORY, unix.RESOLVE_NO_XDEV)
	if err != nil {
		return unanswered(err)
	}
	defer closeFD(fd)
	buf := make([]byte, readSize)
	for {
		n, err := read(func() (int, error) { return unix.ReadDirent(fd, buf) })
		if err != nil || n == 0 {
			return err
		}
		if _, _, names := unix.ParseDirent(buf[:n], -1, nil); len(names) > 0 && !more(names) {
			return nil
		}
	}
}

// Leaving counts the links in a directory's tree that lead out of the folder it
// was held within, and hands each new count to soFar. Links are judged and
// never entered. A broken one has left only if it points outside.
//
// An error is why part of the tree went unread. The count then still holds for
// the rest of it.
func (h *Held) Leaving(ctx context.Context, soFar func(count int)) (int, error) {
	if h.walk.fence == nil {
		return 0, ErrUnexpected
	}
	t := tree{walk: h.walk, soFar: soFar}
	t.read(ctx)
	if err := ctx.Err(); err != nil {
		return t.leaving, err
	}
	return t.leaving, t.unread
}

// tree reads a directory's tree from where walk has reached.
type tree struct {
	walk    *walk
	soFar   func(int)
	leaving int
	// unread is the first reason part of the tree could not be read.
	unread error
}

func (t *tree) read(ctx context.Context) {
	var names []string
	t.note(list(t.walk.at().fd, func(some []string) bool {
		names = append(names, some...)
		return ctx.Err() == nil
	}))
	for _, name := range names {
		if ctx.Err() != nil {
			return
		}
		next, err := t.walk.step(name)
		if errors.Is(err, ErrMissing) {
			// It has gone since the folder was listed.
			continue
		}
		if err != nil {
			t.note(err)
			continue
		}
		t.walk.held = append(t.walk.held, next)
		switch kindOf(next.stat) {
		case KindDirectory:
			t.read(ctx)
		case KindLink:
			t.judge(ctx, next.fd)
		}
		t.walk.release(len(t.walk.held) - 1)
	}
}

// judge follows a link on a walk of its own, which borrows what is held.
func (t *tree) judge(ctx context.Context, link int) {
	target, err := readLink(link)
	if err != nil {
		t.note(unanswered(err))
		return
	}
	w := walk{proc: t.walk.proc, mounts: t.walk.mounts, hooks: t.walk.hooks, fence: t.walk.fence, links: 1}
	// Its own copy, because going up and down again writes over what is there.
	w.held = slices.Clone(t.walk.held[:len(t.walk.held)-1])
	for i := range w.held {
		w.held[i].borrowed = true
	}
	defer func() { w.release(0) }()
	switch err = w.to(ctx, target); {
	case errors.Is(err, ErrLeaves):
		t.leaving++
		t.soFar(t.leaving)
	case !errors.Is(err, ErrMissing):
		t.note(err)
	}
}

func (t *tree) note(err error) {
	if t.unread == nil {
		t.unread = err
	}
}

// Read returns a file's contents, refusing one larger than limit bytes.
func (h *Held) Read(limit int64) ([]byte, error) {
	if h.Kind() != KindFile {
		return nil, ErrNotOrdinary
	}
	if h.stat.Size > uint64(limit) {
		return nil, ErrTooLarge
	}
	// The kernel's entry for a descriptor leads to the very file it holds, where
	// the file's name could by now lead to another.
	fd, err := openat(h.walk.proc.fds, strconv.Itoa(h.fd), unix.O_RDONLY|unix.O_NONBLOCK|unix.O_NOCTTY, 0)
	if err != nil {
		return nil, unanswered(err)
	}
	now, err := statOf(fd)
	if err != nil {
		closeFD(fd)
		return nil, err
	}
	if now.Ino != h.stat.Ino || now.Mnt_id != h.stat.Mnt_id || kindOf(now) != KindFile {
		closeFD(fd)
		return nil, ErrUnexpected
	}
	return readAll(fd, limit)
}

// WorkingDirectory is the directory the program was started in. It asks the
// kernel, because os.Getwd looks up whatever $PWD holds.
func WorkingDirectory() (string, error) {
	buf := make([]byte, unix.PathMax)
	n, err := unix.Getcwd(buf)
	if err != nil {
		return "", explain(err)
	}
	dir := strings.TrimSuffix(string(buf[:n]), "\x00")
	if !strings.HasPrefix(dir, "/") {
		return "", ErrUnexpected
	}
	return dir, nil
}

// openProc confirms that /proc is the kernel's before trusting what it says.
func openProc(root int) (*proc, error) {
	top, err := openat(root, "proc", unix.O_PATH|unix.O_NOFOLLOW, 0)
	if err != nil {
		return nil, unsupported(err)
	}
	defer closeFD(top)
	var fs unix.Statfs_t
	if err = retry(func() error { return unix.Fstatfs(top, &fs) }); err != nil {
		return nil, explain(err)
	}
	if fs.Type != unix.PROC_SUPER_MAGIC {
		return nil, ErrUnsupported
	}
	self, err := openat(top, "self", unix.O_PATH, unix.RESOLVE_NO_XDEV)
	if err != nil {
		return nil, unsupported(err)
	}
	fds, err := openat(self, "fd", unix.O_PATH, unix.RESOLVE_NO_XDEV)
	if err != nil {
		closeFD(self)
		return nil, unsupported(err)
	}
	return &proc{self: self, fds: fds}, nil
}

func (p *proc) close() {
	closeFD(p.self)
	closeFD(p.fds)
}

func (p *proc) mounts() ([]mount, error) {
	fd, err := openat(p.self, "mountinfo", unix.O_RDONLY, unix.RESOLVE_NO_XDEV)
	if err != nil {
		return nil, unsupported(err)
	}
	list, err := readAll(fd, maxMountList)
	if err != nil {
		return nil, err
	}
	return parseMounts(list)
}

// confirm refuses fd unless the mount it is on is listed at place, with nothing
// there that isn't local.
func (p *proc) confirm(mounts []mount, place string, fd int) error {
	id, err := p.mountOf(fd)
	if err != nil {
		return err
	}
	if !isLocalMount(mounts, place, id) {
		return ErrNotLocal
	}
	return nil
}

// mountOf is the number of the mount fd is on. It comes from the kernel's record
// of the descriptor, because statx asks the filesystem.
func (p *proc) mountOf(fd int) (uint64, error) {
	info, err := openat(p.self, "fdinfo/"+strconv.Itoa(fd), unix.O_RDONLY, unix.RESOLVE_NO_XDEV)
	if err != nil {
		return 0, unsupported(err)
	}
	data, err := readAll(info, maxMountList)
	if err != nil {
		return 0, err
	}
	for line := range strings.Lines(string(data)) {
		if number, found := strings.CutPrefix(line, "mnt_id:"); found {
			id, parseErr := strconv.ParseUint(strings.TrimSpace(number), 10, 64)
			if parseErr != nil {
				return 0, ErrUnexpected
			}
			return id, nil
		}
	}
	return 0, ErrUnsupported
}

// errOtherMount never leaves this package.
var errOtherMount = errors.New("on another mount")

func openat(dir int, name string, flags, resolve uint64) (int, error) {
	how := unix.OpenHow{Flags: flags | unix.O_CLOEXEC, Resolve: resolve}
	fd := -1
	err := retry(func() error {
		var openErr error
		fd, openErr = unix.Openat2(dir, name, &how)
		return openErr
	})
	if err != nil {
		return -1, explain(err)
	}
	return fd, nil
}

func statOf(fd int) (unix.Statx_t, error) {
	const want = unix.STATX_BASIC_STATS | unix.STATX_MNT_ID
	var stat unix.Statx_t
	err := retry(func() error {
		return unix.Statx(fd, "", unix.AT_EMPTY_PATH|unix.AT_NO_AUTOMOUNT, want, &stat)
	})
	if err != nil {
		return stat, explain(err)
	}
	if stat.Mask&want != want {
		// An older kernel leaves out what it does not know.
		return stat, ErrUnsupported
	}
	return stat, nil
}

func readLink(fd int) (string, error) {
	buf := make([]byte, unix.PathMax)
	n := 0
	err := retry(func() error {
		var readErr error
		n, readErr = unix.Readlinkat(fd, "", buf)
		return readErr
	})
	if err != nil {
		return "", explain(err)
	}
	if n == 0 || n == len(buf) {
		return "", ErrUnexpected
	}
	return string(buf[:n]), nil
}

// readAll reads at most limit bytes and closes fd.
func readAll(fd int, limit int64) ([]byte, error) {
	defer closeFD(fd)
	var data []byte
	buf := make([]byte, readSize)
	for {
		n, err := read(func() (int, error) { return unix.Read(fd, buf) })
		if err != nil {
			return nil, err
		}
		if n == 0 {
			return data, nil
		}
		data = append(data, buf[:n]...)
		if int64(len(data)) > limit {
			return nil, ErrTooLarge
		}
	}
}

// read is for something already open, where any failure is unexpected.
func read(call func() (int, error)) (int, error) {
	n := 0
	err := retry(func() error {
		var readErr error
		n, readErr = call()
		return readErr
	})
	if err != nil {
		return 0, ErrUnexpected
	}
	return n, nil
}

func kindOf(stat unix.Statx_t) Kind {
	switch stat.Mode & unix.S_IFMT {
	case unix.S_IFREG:
		return KindFile
	case unix.S_IFDIR:
		return KindDirectory
	case unix.S_IFLNK:
		return KindLink
	}
	return KindOther
}

func retry(do func() error) error {
	for {
		if err := do(); !errors.Is(err, unix.EINTR) {
			return err
		}
	}
}

// explain turns a system error into one of this package's own.
func explain(err error) error {
	switch {
	case errors.Is(err, unix.ENOENT), errors.Is(err, unix.ENOTDIR):
		return ErrMissing
	case errors.Is(err, unix.EXDEV):
		return errOtherMount
	case errors.Is(err, unix.EACCES):
		return ErrDenied
	case errors.Is(err, unix.ENOSYS), errors.Is(err, unix.EPERM):
		// A sandbox refuses a call it does not know with EPERM.
		return ErrUnsupported
	}
	return ErrUnexpected
}

// unsupported is for a system without what the walk itself needs, where
// ErrMissing would read as an answer about the path.
func unsupported(err error) error {
	if errors.Is(err, ErrMissing) || errors.Is(err, errOtherMount) {
		return ErrUnsupported
	}
	return err
}

// unanswered is for a question about something already held, which is there by
// definition, so ErrMissing would be wrong.
func unanswered(err error) error {
	if errors.Is(err, ErrMissing) || errors.Is(err, errOtherMount) {
		return ErrUnexpected
	}
	return err
}

func closeFD(fd int) {
	if err := unix.Close(fd); err != nil {
		// Nothing was written, so nothing is lost.
		return
	}
}
