package station

import (
	"context"
	"database/sql"
	"math"
	"path/filepath"
	"testing"

	"github.com/exploded/collimation/internal/analysis"
	"github.com/exploded/collimation/internal/db"
)

func TestRig(t *testing.T) {
	conn, err := db.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	ctx := context.Background()
	st := New(conn, analysis.Config{})

	// First start stores the defaults.
	if err := st.LoadRig(ctx); err != nil {
		t.Fatal(err)
	}
	rows, _ := st.Q.ListSettings(ctx)
	if want := RigSlots*len(rigFields) + 1; len(rows) != want {
		t.Errorf("%d keys stored on first start, want %d", len(rows), want)
	}
	def := analysis.DefaultConfig()
	c := st.Cfg()
	if c.FocalMM != def.FocalMM || c.ApertureMM != def.ApertureMM || c.PixelUM != def.PixelUM ||
		abs(c.PrimaryFRatio-def.PrimaryFRatio) > 1e-9 || abs(c.CorrectorFactor-def.CorrectorFactor) > 1e-9 {
		t.Errorf("default rig config %+v, want %+v", c, def)
	}

	// Saving changes the config and survives a restart.
	r, _ := LoadRig(ctx, st.Q)
	r.PrimaryFocalMM, r.SystemFocalMM, r.ApertureMM = 1200, 1140, 300
	if err := st.SaveRig(ctx, r); err != nil {
		t.Fatal(err)
	}
	st2 := New(conn, analysis.DefaultConfig())
	if err := st2.LoadRig(ctx); err != nil {
		t.Fatal(err)
	}
	if c := st2.Cfg(); c.FocalMM != 1140 || c.PrimaryFRatio != 4 || c.CorrectorFactor != 0.95 {
		t.Errorf("reloaded: focal %v, primary f/%v, corrector %v", c.FocalMM, c.PrimaryFRatio, c.CorrectorFactor)
	}

	r.ApertureMM = 0
	if err := st.SaveRig(ctx, r); err == nil {
		t.Error("a 0 mm aperture was accepted")
	}
}

// Three named rigs; only the active one feeds the calculations.
func TestRigSlots(t *testing.T) {
	conn, err := db.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	ctx := context.Background()

	// A database from before rigs had slots: its rig_* keys become rig 1.
	if err := st0(conn).Q.SetSetting(ctx, db.SetSettingParams{Key: "rig_aperture_mm", Value: "203"}); err != nil {
		t.Fatal(err)
	}
	st := st0(conn)
	if err := st.LoadRig(ctx); err != nil {
		t.Fatal(err)
	}
	rigs, active, err := LoadRigs(ctx, st.Q)
	if err != nil {
		t.Fatal(err)
	}
	if len(rigs) != 3 || active != 1 || rigs[0].ApertureMM != 203 || st.Cfg().ApertureMM != 203 {
		t.Fatalf("%d rigs, active %d, rig 1 aperture %v, config %v", len(rigs), active, rigs[0].ApertureMM, st.Cfg().ApertureMM)
	}
	if rigs[1].Name != "Rig 2" || rigs[2].Slot != 3 {
		t.Errorf("rig 2 %q, rig 3 slot %d", rigs[1].Name, rigs[2].Slot)
	}

	// Editing an inactive rig leaves the config alone.
	r2 := rigs[1]
	r2.Name, r2.ApertureMM = "Travel scope", 130
	if err := st.SaveRig(ctx, r2); err != nil {
		t.Fatal(err)
	}
	if st.Cfg().ApertureMM != 203 {
		t.Errorf("saving rig 2 changed the config: aperture %v", st.Cfg().ApertureMM)
	}

	// Activating it switches the config, and survives a restart.
	if err := st.SetActiveRig(ctx, 2); err != nil {
		t.Fatal(err)
	}
	st2 := st0(conn)
	if err := st2.LoadRig(ctx); err != nil {
		t.Fatal(err)
	}
	if st.Cfg().ApertureMM != 130 || st2.Cfg().ApertureMM != 130 {
		t.Errorf("after activating rig 2: aperture %v, after restart %v", st.Cfg().ApertureMM, st2.Cfg().ApertureMM)
	}
	if r, _ := LoadRig(ctx, st.Q); r.Name != "Travel scope" {
		t.Errorf("active rig %q", r.Name)
	}
	if err := st.SetActiveRig(ctx, 4); err == nil {
		t.Error("rig 4 was activated")
	}
	r2.Name = ""
	if err := st.SaveRig(ctx, r2); err == nil {
		t.Error("an empty name was accepted")
	}
}

func st0(conn *sql.DB) *Station { return New(conn, analysis.Config{}) }

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

// The system focal length and the corrector factor are alternatives.
func TestRigFactor(t *testing.T) {
	form := func(m map[string]string) func(string) (string, bool) {
		return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
	}
	base := func() Rig {
		r := DefaultRig()
		r.PrimaryFocalMM, r.SystemFocalMM = 1000, 950
		r.deriveFactor()
		return r
	}

	// Factor changed: system follows.
	r := base()
	if err := r.Apply(form(map[string]string{"rig_system_focal_mm": "950.0", factorKey: "0,9"})); err != nil {
		t.Fatal(err)
	}
	if r.SystemFocalMM != 900 || r.CorrectorFactor != 0.9 {
		t.Errorf("factor 0.9: system %v, factor %v", r.SystemFocalMM, r.CorrectorFactor)
	}

	// System changed: factor follows.
	r = base()
	if err := r.Apply(form(map[string]string{"rig_system_focal_mm": "1100", factorKey: "0.9500"})); err != nil {
		t.Fatal(err)
	}
	if r.SystemFocalMM != 1100 || math.Abs(r.CorrectorFactor-1.1) > 1e-12 {
		t.Errorf("system 1100: factor %v", r.CorrectorFactor)
	}

	// Only the primary changed: the factor is kept.
	r = base()
	if err := r.Apply(form(map[string]string{"rig_primary_focal_mm": "1200", "rig_system_focal_mm": "950.0", factorKey: "0.9500"})); err != nil {
		t.Fatal(err)
	}
	if math.Abs(r.SystemFocalMM-1140) > 1e-9 {
		t.Errorf("primary 1200: system %v, want 1140", r.SystemFocalMM)
	}

	// Both changed and disagreeing: refused.
	r = base()
	if err := r.Apply(form(map[string]string{"rig_system_focal_mm": "1100", factorKey: "0.8"})); err == nil {
		t.Error("disagreeing system focal length and factor were accepted")
	}
}
