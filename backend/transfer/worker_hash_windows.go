//go:build windows && !croc_no_tailcat

package transfer

// Pinned to the verified Go 1.27.5 Windows x64 worker built from the
// repository's pinned Croc v11.6.4 commit and manifest-only patch.
const PinnedWorkerSHA256 = "C6CBBFED02C8A9054091EE9D8897B63AE0B638E70D7119C8BFE9FF427B3F40B6"
