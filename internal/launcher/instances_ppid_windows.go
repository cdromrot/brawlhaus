package launcher

// parentPid is not needed on Windows: cleanup matches by image name and only
// excludes the calling pids, so the ancestor walk is skipped there.
func parentPid(child int) int { return 0 }
