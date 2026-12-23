package server

// Hooks defines optional runtime extension points for embedding or extending Server.
// All fields are optional; nil callbacks impose no restrictions.
type Hooks struct {
	// AuthorizeDevice is called when a device registers (isNew=true) or authenticates (isNew=false).
	// Returning a non-nil error rejects the device request.
	AuthorizeDevice func(deviceID string, isNew bool, enrollTokenID, enrollLabel string) error

	// OnDeviceEnrolled is called after a new device completes registration.
	OnDeviceEnrolled func(deviceID, hostname, enrollTokenID, enrollLabel string)

	// AllowSessionPair is called before binding a session to a device.
	// isShare is true for guest share grants and false for owner sessions.
	AllowSessionPair func(deviceID string, isShare bool, currentOwnerCount, currentShareCount int) error

	// MaxSSEPerSession returns an optional per-session SSE stream cap (<= 0 means unlimited).
	MaxSSEPerSession func(sessionID string) int

	// AllowAssetUpload is called before persisting an uploaded asset for a device.
	// Returning a non-nil error rejects the upload with 413 Request Entity Too Large.
	AllowAssetUpload func(deviceID string, currentUsedBytes, addBytes int64) error
}

// ServerStats exposes lightweight runtime counts for embedders.
type ServerStats struct {
	EnrollMode        string `json:"enrollMode"`
	DeviceCount       int    `json:"deviceCount"`
	OnlineDeviceCount int    `json:"onlineDeviceCount"`
	SessionCount      int    `json:"sessionCount"`
	PendingTokenCount int    `json:"pendingTokenCount"`
	ActiveSSECount    int    `json:"activeSseCount"`
}

// DeviceSummary exposes per-device status and session counts for embedders.
type DeviceSummary struct {
	DeviceID          string `json:"deviceId"`
	Hostname          string `json:"hostname"`
	Online            bool   `json:"online"`
	LastSeen          int64  `json:"lastSeen,omitempty"`
	CreatedAt         int64  `json:"createdAt"`
	SessionCount      int    `json:"sessionCount"`
	OwnerSessionCount int    `json:"ownerSessionCount"`
	ShareSessionCount int    `json:"shareSessionCount"`
}
