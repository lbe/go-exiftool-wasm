package exiftool

// volumeMount is a host volume that the guest reaches through its own hidden
// preopen. Only Windows builds create volume mounts. On Linux, macOS and
// FreeBSD the root preopen at "/" covers every host path.
type volumeMount struct {
	key       string // volume identity, such as "C:" or `\\srv\share` in lower case
	guestPath string // preopen guest path, such as "/:c"
	hostRoot  string // host directory of the preopen, such as `C:\`
}

// moduleFDs records the guest file descriptors of the preopens that
// buildModuleConfig creates, for the path translation on Windows.
type moduleFDs struct {
	root int32            // fd of the "/" preopen
	dev  int32            // fd of the "/dev" preopen
	vols map[string]int32 // fd of each volume preopen, by volumeMount.key
}

// firstPreopenFD is the guest file descriptor of the first preopen. WASI
// reserves 0, 1 and 2 for stdio, and wasm2go-wasi-host numbers preopens in the
// order they were added.
const firstPreopenFD = 3
