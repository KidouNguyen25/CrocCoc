package main

import "croccoc/backend/storeauth"

// VerifyStoreDistribution reports the current installation channel and, for
// CrocCoc's Store package identity, the Microsoft Store app-license state.
// A transient Store-service failure is informational: it never disables file
// transfer or replaces the direct-download Web Trust verification.
func (a *App) VerifyStoreDistribution() storeauth.Result {
	return storeauth.Verify()
}
