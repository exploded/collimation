package web

import (
	"strings"
	"testing"

	"github.com/exploded/collimation/internal/analysis"
	"github.com/exploded/collimation/internal/db"
)

// at12 is the scope of the 6 Oct reading: AT12IN, 305 mm at f/3.79 in Hα,
// so the critical focus zone is ±23 µm.
func at12() analysis.Config {
	c := analysis.DefaultConfig()
	c.ApertureMM, c.FocalMM, c.PrimaryFRatio, c.CorrectorFactor = 305, 1156, 4.0, 0.95
	c.SecondaryHeightMM, c.SecondaryToFocusMM, c.SecondaryMinorMM = 925, 275, 101.6
	c.WavelengthNM = 656
	return c
}

// The 6 Oct reading under thin cloud: 2.7 mrad of tilt puts the corners
// outside ±23 µm, and the noisy pupil fit is flagged.
func TestBalanceViewCloudyNight(t *testing.T) {
	m := db.Measurement{TiltX: -2.65, TiltY: 0.45, TiltErr: 0.5, StepUm: 3.29,
		ShadowXMm: -9.9, ShadowYMm: 1.46, HubXMm: -8.48, HubYMm: 3.21, PupilErrMm: 3.6, IntraHigh: -1, PupilRough: 1}
	b := balanceView(m, nil, at12())
	if b.Level != "bad" || !strings.Contains(b.Verdict, "±23 µm") {
		t.Errorf("level %q, verdict %q: want outside the ±23 µm zone", b.Level, b.Verdict)
	}
	if !b.PupilRough || b.TiltRough {
		t.Errorf("pupil rough %v, tilt rough %v: want true, false", b.PupilRough, b.TiltRough)
	}
	// 1.2 mrad: corners at 17 µm, inside the zone.
	m.TiltX, m.TiltY, m.TiltErr = 1.2, 0, 0.2
	if b := balanceView(m, nil, at12()); b.Level != "soft" {
		t.Errorf("1.2 mrad: level %q, want soft", b.Level)
	}
}

// The derived tolerances follow the rig.
func TestBalanceFromRig(t *testing.T) {
	c := at12()
	if v := c.DesignOffsetMM(); v < 6.3 || v > 6.4 {
		t.Errorf("AT12 design offset %.2f mm, want 6.35", v)
	}
	if v := c.HalfDiagMM(); v < 14.0 || v > 14.2 {
		t.Errorf("half diagonal %.2f mm, want 14.1", v)
	}
}
