package internal

import "time"

// KEY_MAX_SIZE specifies the maximum size in bytes for an encryption key
// that can be uploaded and downloaded from the service.
const KEY_MAX_SIZE = 128 * 1024

var ServerAvailableDurations = []time.Duration{
	3 * 24 * 7 * time.Hour,
	24 * 7 * time.Hour,
	48 * time.Hour,
	3 * time.Hour,
}
