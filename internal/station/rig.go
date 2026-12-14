package station

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/exploded/collimation/internal/analysis"
	"github.com/exploded/collimation/internal/db"
)

// RigSlots is how many rigs can be stored.
const RigSlots = 3

// Rig is a telescope, camera and focuser, edited on the Rig page and stored
// in SQLite: slot 1 under rig_* keys (as before there were slots), slots 2
// and 3 under rig2_* and rig3_*. Every calculation uses the active rig
// through Station.Cfg().
type Rig struct {
	Slot           int     // 1..RigSlots; not stored
	Name           string  // chosen by the user
	ApertureMM     float64 // clear aperture
	PrimaryFocalMM float64 // primary mirror focal length
	SystemFocalMM  float64 // with the corrector
	// CorrectorFactor is SystemFocalMM / PrimaryFocalMM. It is not stored:
	// the system focal length is, and the form accepts either.
	CorrectorFactor    float64
	SecondaryMinorMM   float64 // secondary minor axis
	SecondaryHeightMM  float64 // primary face to secondary centre, u
	SecondaryToFocusMM float64 // secondary centre to focus, d
	PixelUM            float64
	SensorW, SensorH   int // px
	SatADU             float64
	StepUM             float64 // focuser travel per step, first guess
	WavelengthNM       float64 // for the critical focus zone
}

// DefaultRig is analysis.DefaultConfig as a Rig: it is stored on first start.
func DefaultRig() Rig { return DefaultRigSlot(1) }

// DefaultRigSlot is the default rig for a slot: the same values, named
// after the default scope in slot 1 and "Rig n" in the others.
func DefaultRigSlot(slot int) Rig {
	r := RigFromConfig(analysis.DefaultConfig())
	r.Slot = slot
	r.Name = "AT12IN"
	if slot != 1 {
		r.Name = fmt.Sprintf("Rig %d", slot)
	}
	return r
}

// rigKey is the settings key of a rig value in a slot. The form uses the
// slot 1 spelling, rig_<suffix>, for whichever rig it edits.
func rigKey(slot int, suffix string) string {
	if slot == 1 {
		return "rig_" + suffix
	}
	return fmt.Sprintf("rig%d_%s", slot, suffix)
}

// activeRigKey stores the slot of the active rig.
const activeRigKey = "rig_active"

// RigFromConfig reads a Rig out of an analysis config.
func RigFromConfig(c analysis.Config) Rig {
	return Rig{
		ApertureMM:         c.ApertureMM,
		PrimaryFocalMM:     c.PrimaryFRatio * c.ApertureMM,
		SystemFocalMM:      c.SystemFocalMM(),
		CorrectorFactor:    c.SystemFocalMM() / (c.PrimaryFRatio * c.ApertureMM),
		SecondaryMinorMM:   c.SecondaryMinorMM,
		SecondaryHeightMM:  c.SecondaryHeightMM,
		SecondaryToFocusMM: c.SecondaryToFocusMM,
		PixelUM:            c.PixelUM,
		SensorW:            c.SensorW,
		SensorH:            c.SensorH,
		SatADU:             c.Sat,
		StepUM:             c.StepUM,
		WavelengthNM:       c.WavelengthNM,
	}
}

// Config turns the rig into the analysis config (MaxStars and Regions keep
// their defaults).
func (r Rig) Config() analysis.Config {
	c := analysis.DefaultConfig()
	c.ApertureMM = r.ApertureMM
	c.FocalMM = r.SystemFocalMM
	c.PrimaryFRatio = r.PrimaryFocalMM / r.ApertureMM
	c.CorrectorFactor = r.SystemFocalMM / r.PrimaryFocalMM
	c.SecondaryMinorMM = r.SecondaryMinorMM
	c.SecondaryHeightMM = r.SecondaryHeightMM
	c.SecondaryToFocusMM = r.SecondaryToFocusMM
	c.PixelUM = r.PixelUM
	c.SensorW, c.SensorH = r.SensorW, r.SensorH
	c.Sat = r.SatADU
	c.StepUM = r.StepUM
	c.WavelengthNM = r.WavelengthNM
	return c
}

// PrimaryFRatio and SystemFRatio are shown on the Rig page.
func (r Rig) PrimaryFRatio() float64 { return r.PrimaryFocalMM / r.ApertureMM }
func (r Rig) SystemFRatio() float64  { return r.SystemFocalMM / r.ApertureMM }

// rigFields are keyed by suffix: see rigKey.
var rigFields = []field[Rig]{
	strField("name", func(r *Rig) *string { return &r.Name }),
	floatField("aperture_mm", func(r *Rig) *float64 { return &r.ApertureMM }),
	floatField("primary_focal_mm", func(r *Rig) *float64 { return &r.PrimaryFocalMM }),
	floatField("system_focal_mm", func(r *Rig) *float64 { return &r.SystemFocalMM }),
	floatField("secondary_minor_mm", func(r *Rig) *float64 { return &r.SecondaryMinorMM }),
	floatField("secondary_height_mm", func(r *Rig) *float64 { return &r.SecondaryHeightMM }),
	floatField("secondary_to_focus_mm", func(r *Rig) *float64 { return &r.SecondaryToFocusMM }),
	floatField("pixel_um", func(r *Rig) *float64 { return &r.PixelUM }),
	intField("sensor_w", func(r *Rig) *int { return &r.SensorW }),
	intField("sensor_h", func(r *Rig) *int { return &r.SensorH }),
	floatField("sat_adu", func(r *Rig) *float64 { return &r.SatADU }),
	floatField("step_um", func(r *Rig) *float64 { return &r.StepUM }),
	floatField("wavelength_nm", func(r *Rig) *float64 { return &r.WavelengthNM }),
}

// LoadRigs reads all rigs and the active slot. A slot without stored keys
// (first start, or a database from before rigs had slots) gets its defaults
// stored; a missing or bad key keeps its default.
func LoadRigs(ctx context.Context, q *db.Queries) ([]Rig, int, error) {
	rows, err := q.ListSettings(ctx)
	if err != nil {
		return nil, 1, err
	}
	m := map[string]string{}
	for _, row := range rows {
		m[row.Key] = row.Value
	}
	rigs := make([]Rig, RigSlots)
	for i := range rigs {
		slot := i + 1
		r := DefaultRigSlot(slot)
		missing := false
		for _, f := range rigFields {
			if v, ok := m[rigKey(slot, f.key)]; ok {
				_ = f.set(&r, v)
			} else {
				missing = true
			}
		}
		if r.Name == "" {
			r.Name = DefaultRigSlot(slot).Name
		}
		r.deriveFactor()
		if missing {
			if err := r.Save(ctx, q); err != nil {
				return nil, 1, err
			}
		}
		rigs[i] = r
	}
	active, err := strconv.Atoi(m[activeRigKey])
	if err != nil || active < 1 || active > RigSlots {
		active = 1
		if err := q.SetSetting(ctx, db.SetSettingParams{Key: activeRigKey, Value: "1"}); err != nil {
			return nil, 1, err
		}
	}
	return rigs, active, nil
}

// LoadRig reads the active rig.
func LoadRig(ctx context.Context, q *db.Queries) (Rig, error) {
	rigs, active, err := LoadRigs(ctx, q)
	if err != nil {
		return DefaultRig(), err
	}
	return rigs[active-1], nil
}

// LoadRigSlot reads the rig in a slot.
func LoadRigSlot(ctx context.Context, q *db.Queries, slot int) (Rig, error) {
	if slot < 1 || slot > RigSlots {
		return Rig{}, fmt.Errorf("no rig %d: there are %d", slot, RigSlots)
	}
	rigs, _, err := LoadRigs(ctx, q)
	if err != nil {
		return DefaultRigSlot(slot), err
	}
	return rigs[slot-1], nil
}

func (r *Rig) deriveFactor() {
	if r.PrimaryFocalMM > 0 {
		r.CorrectorFactor = r.SystemFocalMM / r.PrimaryFocalMM
	}
}

// factorKey is the form key of the corrector factor, the alternative to
// rig_system_focal_mm.
const factorKey = "rig_corrector_factor"

// factorTol is how far a submitted factor may differ from the current one
// and still count as unchanged: the form shows it to 4 decimals.
const factorTol = 5e-5

// Save writes the rig into its slot.
func (r Rig) Save(ctx context.Context, q *db.Queries) error {
	if r.Slot < 1 || r.Slot > RigSlots {
		return fmt.Errorf("no rig %d: there are %d", r.Slot, RigSlots)
	}
	for _, f := range rigFields {
		if err := q.SetSetting(ctx, db.SetSettingParams{Key: rigKey(r.Slot, f.key), Value: f.get(&r)}); err != nil {
			return err
		}
	}
	return nil
}

// Apply sets the rig from form values (only keys that are present). The
// system focal length and the corrector factor are alternatives: whichever
// was changed sets the other. If neither was, the factor is kept, so a new
// primary focal length moves the system focal length with it.
func (r *Rig) Apply(get func(string) (string, bool)) error {
	old := *r
	for _, f := range rigFields {
		if v, ok := get(rigKey(1, f.key)); ok {
			if err := f.set(r, v); err != nil {
				return err
			}
		}
	}
	factor := old.CorrectorFactor
	factorSet := false
	if v, ok := get(factorKey); ok && strings.TrimSpace(v) != "" {
		k, err := strconv.ParseFloat(strings.TrimSpace(strings.ReplaceAll(v, ",", ".")), 64)
		if err != nil {
			return fmt.Errorf("corrector factor: %q is not a number", v)
		}
		if math.Abs(k-old.CorrectorFactor) > factorTol {
			factor, factorSet = k, true
		}
	}
	// The form shows the system focal length to 0.1 mm.
	systemSet := math.Abs(r.SystemFocalMM-old.SystemFocalMM) > 0.05
	if !systemSet {
		r.SystemFocalMM = old.SystemFocalMM
	}
	switch {
	case factorSet && systemSet && math.Abs(r.PrimaryFocalMM*factor-r.SystemFocalMM) > 0.5:
		return fmt.Errorf("system focal length %.1f mm and corrector factor %.4f disagree (%.0f mm × %.4f = %.1f mm): change only one of them",
			r.SystemFocalMM, factor, r.PrimaryFocalMM, factor, r.PrimaryFocalMM*factor)
	case systemSet:
		r.deriveFactor()
	default:
		r.SystemFocalMM = r.PrimaryFocalMM * factor
		r.CorrectorFactor = factor
	}
	return r.Validate()
}

// Validate checks that the values make sense.
func (r Rig) Validate() error {
	switch {
	case r.Name == "":
		return fmt.Errorf("the rig needs a name")
	case len([]rune(r.Name)) > 40:
		return fmt.Errorf("the rig name is longer than 40 characters")
	case r.ApertureMM <= 0:
		return fmt.Errorf("aperture must be more than 0 mm")
	case r.PrimaryFocalMM <= 0 || r.SystemFocalMM <= 0:
		return fmt.Errorf("focal lengths must be more than 0 mm")
	case r.SystemFocalMM/r.PrimaryFocalMM < 0.5 || r.SystemFocalMM/r.PrimaryFocalMM > 2:
		return fmt.Errorf("corrector factor %.3f (system %.0f mm / primary %.0f mm) is not between 0.5 and 2: check them", r.SystemFocalMM/r.PrimaryFocalMM, r.SystemFocalMM, r.PrimaryFocalMM)
	case r.SecondaryMinorMM <= 0 || r.SecondaryMinorMM >= r.ApertureMM:
		return fmt.Errorf("secondary minor axis must be between 0 and the aperture")
	case r.SecondaryHeightMM <= 0 || r.SecondaryToFocusMM <= 0:
		return fmt.Errorf("tube distances must be more than 0 mm")
	case r.SecondaryHeightMM >= r.PrimaryFocalMM:
		return fmt.Errorf("the secondary must sit closer to the primary than its focal length")
	case r.PixelUM <= 0 || r.PixelUM > 30:
		return fmt.Errorf("pixel size must be between 0 and 30 µm")
	case r.SensorW < 100 || r.SensorH < 100:
		return fmt.Errorf("sensor size must be at least 100 × 100 px")
	case r.SatADU <= 1000:
		return fmt.Errorf("saturation must be more than 1000 ADU")
	case r.StepUM <= 0:
		return fmt.Errorf("focuser step must be more than 0 µm")
	case r.WavelengthNM < 300 || r.WavelengthNM > 1100:
		return fmt.Errorf("wavelength must be 300 to 1100 nm")
	}
	return nil
}

// Cfg returns the analysis config for the current rig.
func (s *Station) Cfg() analysis.Config {
	s.cfgMu.RLock()
	defer s.cfgMu.RUnlock()
	return s.cfg
}

// LoadRig loads the active rig from the database (storing the defaults on
// first start) and uses it from now on.
func (s *Station) LoadRig(ctx context.Context) error {
	r, err := LoadRig(ctx, s.Q)
	if err != nil {
		return err
	}
	s.setCfg(r.Config())
	return nil
}

// SaveRig stores a rig in its slot; if it is the active one, it is used
// from now on. A job already running keeps the config it started with.
func (s *Station) SaveRig(ctx context.Context, r Rig) error {
	if err := r.Validate(); err != nil {
		return err
	}
	if err := r.Save(ctx, s.Q); err != nil {
		return err
	}
	return s.LoadRig(ctx)
}

// SetActiveRig makes the rig in slot the one every calculation uses.
func (s *Station) SetActiveRig(ctx context.Context, slot int) error {
	if slot < 1 || slot > RigSlots {
		return fmt.Errorf("no rig %d: there are %d", slot, RigSlots)
	}
	if err := s.Q.SetSetting(ctx, db.SetSettingParams{Key: activeRigKey, Value: strconv.Itoa(slot)}); err != nil {
		return err
	}
	return s.LoadRig(ctx)
}

func (s *Station) setCfg(c analysis.Config) {
	s.cfgMu.Lock()
	s.cfg = c
	s.cfgMu.Unlock()
}
