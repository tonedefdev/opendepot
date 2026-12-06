//go:build windows

package main

// Windows has no O_NOFOLLOW; the pre-check still refuses symlinks.
const noFollowFlag = 0
