package analysis

// at12Config is the scope the tests' reference values were measured on:
// AT12IN (305 mm f/4 primary, 1156 mm system, Wynne 0.95×), ASI2600MM,
// u = 925 mm, d = 275 mm. It is pinned here, with the focal length from the
// FITS header as before rigs, so the tests don't depend on the defaults.
func at12Config() Config {
	c := DefaultConfig()
	c.ApertureMM, c.FocalMM, c.PrimaryFRatio, c.CorrectorFactor = 305, 0, 4.0, 0.95
	c.StepUM = 3.36
	c.SecondaryHeightMM, c.SecondaryToFocusMM = 925, 275
	return c
}
