//go:build windows && !croc_no_tailcat

package transfer

// Pinned to the verified Go 1.27.5 Windows x64 worker built from the
// repository's pinned Croc v11.6.4 commit and manifest-only patch.
const PinnedWorkerSHA256 = "A9F846169B59EF31E7D4DE4EB8451B22B2AB0C4C5BA1404D111C1F3F0BA2C890"
