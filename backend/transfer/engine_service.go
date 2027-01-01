package transfer

import (
	"crypto/rand"
	"encoding/hex"
)

// EngineServiceConfig supplies non-secret engine location and relay settings.
// Transfer credentials travel only through the private worker pipe.
type EngineServiceConfig struct {
	WorkerPath     string
	RelayAddress   string
	RelayPassword  string
	RelayLabel     string
	RelayConfigErr error
	EventSink      func(Update)
	// Policy is read when a transfer starts; nil means the defaults.
	Policy func() RuntimePolicy
}

// SessionOptions overrides the configured relay for one transfer, for example
// with a relay in the local network. Such a transfer cannot be resumed later.
type SessionOptions struct {
	RelayAddress  string
	RelayPassword string
}

// EngineController extends the bootstrap Service with receive consent and
// sender-code reads required by the desktop host.
type EngineController interface {
	Service
	DecideReceive(transferID, offerID string, accept bool) (bool, error)
	GetReceiveOffer(transferID string) (ReceiveOffer, bool)
	GetTransferSnapshot(transferID string) (SessionSnapshot, bool)
	GetTransferUpdate(transferID string) (Update, bool)
	GetSendCode(transferID string) (string, bool)
	Shutdown()
}

func newConnectionCode() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", ErrWorkerUnavailable
	}
	return hex.EncodeToString(raw[:]), nil
}
