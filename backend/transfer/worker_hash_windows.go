//go:build windows && !croc_no_tailcat

package transfer

// Pinned to the verified Go 1.27.4 Windows x64 worker built from the
// repository's pinned Croc v11.6.4 commit and manifest-only patch.
const PinnedWorkerSHA256 = "753C86CBBBF021A7070D69A47A233ED879939CED4C31C7C21D2A5D98EE30B5C4"
