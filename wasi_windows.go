//go:build windows

package exiftool

// interceptedPathCalls lists the wasihost.State methods that take a guest path
// and that wasiState overrides on Windows to translate that path. A test fails
// if wasihost.State gains a path method that is not in this list.
var interceptedPathCalls = []string{
	"Xpath_create_directory",
	"Xpath_filestat_get",
	"Xpath_filestat_set_times",
	"Xpath_link",
	"Xpath_open",
	"Xpath_readlink",
	"Xpath_remove_directory",
	"Xpath_rename",
	"Xpath_symlink",
	"Xpath_unlink_file",
}

// mapPath translates the guest path at (ptr, n) for a call on dirfd. It returns
// the fd and the address and length of the path to pass to wasihost.State.
// A translated path goes into scratch slot slot. A non-zero errno means the
// call must fail with it.
func (w *wasiState) mapPath(slot int, dirfd, ptr, n int32) (fd, pathPtr, pathLen, errno int32) {
	m := w.paths
	if m == nil {
		return dirfd, ptr, n, 0
	}
	mem := w.mem()
	fd, rel, errno, mapped := m.target(dirfd, string(mem[ptr:ptr+n]))
	if !mapped {
		return dirfd, ptr, n, 0
	}
	if errno != 0 {
		return 0, 0, 0, errno
	}
	if len(rel) > scratchSlot {
		return 0, 0, 0, errnoNameTooLong
	}
	dst := m.scratch + int32(slot*scratchSlot)
	copy(mem[dst:], rel)
	return fd, dst, int32(len(rel)), 0
}

func (w *wasiState) Xpath_open(dirfd, lookupFlags, pathPtr, pathLen, oflags int32, rightsBase, rightsInheriting int64, fdFlags, fdPtr int32) int32 {
	fd, p, n, errno := w.mapPath(0, dirfd, pathPtr, pathLen)
	if errno != 0 {
		return errno
	}
	return w.State.Xpath_open(fd, lookupFlags, p, n, oflags, rightsBase, rightsInheriting, fdFlags, fdPtr)
}

func (w *wasiState) Xpath_filestat_get(dirfd, flags, pathPtr, pathLen, bufPtr int32) int32 {
	fd, p, n, errno := w.mapPath(0, dirfd, pathPtr, pathLen)
	if errno != 0 {
		return errno
	}
	return w.State.Xpath_filestat_get(fd, flags, p, n, bufPtr)
}

func (w *wasiState) Xpath_filestat_set_times(dirfd, flags, pathPtr, pathLen int32, atim, mtim int64, fstFlags int32) int32 {
	fd, p, n, errno := w.mapPath(0, dirfd, pathPtr, pathLen)
	if errno != 0 {
		return errno
	}
	return w.State.Xpath_filestat_set_times(fd, flags, p, n, atim, mtim, fstFlags)
}

func (w *wasiState) Xpath_create_directory(dirfd, pathPtr, pathLen int32) int32 {
	fd, p, n, errno := w.mapPath(0, dirfd, pathPtr, pathLen)
	if errno != 0 {
		return errno
	}
	return w.State.Xpath_create_directory(fd, p, n)
}

func (w *wasiState) Xpath_remove_directory(dirfd, pathPtr, pathLen int32) int32 {
	fd, p, n, errno := w.mapPath(0, dirfd, pathPtr, pathLen)
	if errno != 0 {
		return errno
	}
	return w.State.Xpath_remove_directory(fd, p, n)
}

func (w *wasiState) Xpath_unlink_file(dirfd, pathPtr, pathLen int32) int32 {
	fd, p, n, errno := w.mapPath(0, dirfd, pathPtr, pathLen)
	if errno != 0 {
		return errno
	}
	return w.State.Xpath_unlink_file(fd, p, n)
}

func (w *wasiState) Xpath_readlink(dirfd, pathPtr, pathLen, bufPtr, bufLen, nreadPtr int32) int32 {
	fd, p, n, errno := w.mapPath(0, dirfd, pathPtr, pathLen)
	if errno != 0 {
		return errno
	}
	return w.State.Xpath_readlink(fd, p, n, bufPtr, bufLen, nreadPtr)
}

// Xpath_symlink translates only the path of the new link. The old path is the
// link's content, which the host stores as given.
func (w *wasiState) Xpath_symlink(oldPathPtr, oldPathLen, dirfd, newPathPtr, newPathLen int32) int32 {
	fd, p, n, errno := w.mapPath(0, dirfd, newPathPtr, newPathLen)
	if errno != 0 {
		return errno
	}
	return w.State.Xpath_symlink(oldPathPtr, oldPathLen, fd, p, n)
}

func (w *wasiState) Xpath_link(oldDirfd, oldFlags, oldPathPtr, oldPathLen, newDirfd, newPathPtr, newPathLen int32) int32 {
	oldFD, oldP, oldN, errno := w.mapPath(0, oldDirfd, oldPathPtr, oldPathLen)
	if errno != 0 {
		return errno
	}
	newFD, newP, newN, errno := w.mapPath(1, newDirfd, newPathPtr, newPathLen)
	if errno != 0 {
		return errno
	}
	return w.State.Xpath_link(oldFD, oldFlags, oldP, oldN, newFD, newP, newN)
}

func (w *wasiState) Xpath_rename(oldDirfd, oldPathPtr, oldPathLen, newDirfd, newPathPtr, newPathLen int32) int32 {
	oldFD, oldP, oldN, errno := w.mapPath(0, oldDirfd, oldPathPtr, oldPathLen)
	if errno != 0 {
		return errno
	}
	newFD, newP, newN, errno := w.mapPath(1, newDirfd, newPathPtr, newPathLen)
	if errno != 0 {
		return errno
	}
	return w.State.Xpath_rename(oldFD, oldP, oldN, newFD, newP, newN)
}
