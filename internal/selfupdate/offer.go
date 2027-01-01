package selfupdate

// Offer pins the release shown in the confirmation dialog.
type Offer struct {
	Tag, Digest              string
	Size                     int64
	Available, StableCurrent bool
}
