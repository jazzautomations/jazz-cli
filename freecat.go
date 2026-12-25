package main

// freecat.go: the catalog of free models, as data.
//
// Free ids change every few weeks, and each change used to need an edit here,
// a release and an update on every machine. On 25/12/2026 the keyless default
// answered 404 on three providers at once while the daily check could only
// open an issue. Now catalog/free-models.json holds the list: a CI job probes
// it every day and commits what changed (freesync.go), and an installed jazz
// fetches the file once a day, and again when a model turns out to be gone.
//
// The file is data from the network, so it can only choose among models:
// fcValid accepts ids of the built-in free providers, never a URL, a key, a
// paid model or a setting. The newer of the embedded and the fetched copy wins.

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

//go:embed catalog/free-models.json
var fcBuiltin []byte

const (
	fcURL     = "https://raw.githubusercontent.com/" + pfUpdateRepo + "/main/catalog/free-models.json"
	fcMaxSize = 256 << 10
	fcTTL     = 24 * time.Hour
)

type fcModel struct {
	Ref     string   `json:"ref"`
	Q       int      `json:"q"`
	Context int      `json:"context,omitempty"`
	MaxOut  int      `json:"max_out,omitempty"`
	Tiers   []string `json:"tiers"`
	Exam    int      `json:"exam"`    // tasks passed, of fcExamSize (freesync.go)
	LastOK  string   `json:"last_ok"` // day of the last exam it answered
}

type fcCatalog struct {
	V        int               `json:"v"`
	Updated  string            `json:"updated"`
	Defaults map[string]string `json:"defaults"` // provider -> model id
	KiloFast []string          `json:"kilo_fast"`
	Models   []fcModel         `json:"models"`
	Retired  []string          `json:"retired"` // former keyless defaults: saved configs migrate
	Dead     map[string]string `json:"dead"`    // ref -> day it was found removed
}

// fcProviders may appear in the catalog. The value says whether only ids
// marked free by the router are accepted (they also sell paid models).
var fcProviders = map[string]bool{"kilo": true, "openrouter": true, "nvidia": false, "groq": false}

var fcIDRx = lazyRx(`^[A-Za-z0-9][A-Za-z0-9._/:-]{0,119}$`)

func fcValidRef(ref string) bool {
	prov, id := SplitModel(ref)
	freeOnly, ok := fcProviders[prov]
	return ok && fcIDRx.R().MatchString(id) && !strings.Contains(id, "..") && (!freeOnly || pvFreeID(id))
}

func fcParse(b []byte) (*fcCatalog, error) {
	if len(b) > fcMaxSize {
		return nil, errors.New("catálogo grande demais")
	}
	var c fcCatalog
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, err
	}
	return &c, c.valid()
}

func (c *fcCatalog) valid() error {
	if c.V != 1 {
		return fmt.Errorf("versão de catálogo desconhecida: %d", c.V)
	}
	if _, err := time.Parse(time.RFC3339, c.Updated); err != nil {
		return err
	}
	if c.Defaults["kilo"] == "" || len(c.Models) == 0 || len(c.Models) > 200 {
		return errors.New("catálogo sem modelo padrão ou sem modelos")
	}
	for prov, id := range c.Defaults {
		if !fcValidRef(prov + "/" + id) {
			return fmt.Errorf("padrão inválido: %s/%s", prov, id)
		}
	}
	for _, id := range c.KiloFast {
		if !fcValidRef("kilo/" + id) {
			return fmt.Errorf("modelo inválido: kilo/%s", id)
		}
	}
	for _, m := range c.Models {
		if !fcValidRef(m.Ref) || m.Q < 1 || m.Q > 85 || m.Context < 0 || m.MaxOut < 0 {
			return fmt.Errorf("modelo inválido: %q", m.Ref)
		}
		for _, t := range m.Tiers {
			switch t {
			case "free", "fast", "coder", "smart", "long":
			default:
				return fmt.Errorf("%s: tier inválido %q", m.Ref, t)
			}
		}
	}
	return nil
}

var (
	fcMu      sync.Mutex
	fcCur     *fcCatalog
	fcCurPath string
)

func fcPath() string { return filepath.Join(dataDir(), "free-models.json") }

// fcGet returns the catalog in use: the newer of the embedded and the fetched.
func fcGet() *fcCatalog {
	fcMu.Lock()
	defer fcMu.Unlock()
	p := fcPath()
	if fcCur != nil && fcCurPath == p {
		return fcCur
	}
	base, err := fcParse(fcBuiltin)
	if err != nil {
		panic("catalog/free-models.json: " + err.Error()) // locked by TestFreeCatalogBuiltin
	}
	if b, err := os.ReadFile(p); err == nil {
		if got, err := fcParse(b); err == nil && got.Updated > base.Updated {
			base = got
		}
	}
	fcCur, fcCurPath = base, p
	return base
}

// kiloDefaultModel is the keyless default.
func kiloDefaultModel() string { return fcGet().Defaults["kilo"] }

// kiloFastFree are the other free Kilo models that pass the exam; they follow
// the default in the implicit chain.
func kiloFastFree() []string { return fcGet().KiloFast }

// kiloRetired: a former keyless default. A config that saved it migrates to
// the current one; naming it with -m still tries it, so the user gets the
// provider's real 404 instead of a hidden rewrite.
func kiloRetired(id string) bool {
	return id == pvOldKiloDefault || pvHas(fcGet().Retired, id)
}

// fcOverlay applies the catalog to the curated presets: its models win, and a
// curated model found removed leaves.
func fcOverlay(m map[string]*ModelConf) {
	c := fcGet()
	for ref := range c.Dead {
		delete(m, ref)
	}
	for _, x := range c.Models {
		mc := &ModelConf{Q: x.Q, Context: x.Context, MaxOut: x.MaxOut, Tiers: append([]string(nil), x.Tiers...)}
		if old := m[x.Ref]; old != nil { // keep hand-set limits and tiers
			mc.Limits, mc.MaxReq, mc.MaxTokens, mc.Effort = old.Limits, old.MaxReq, old.MaxTokens, old.Effort
			for _, t := range old.Tiers {
				if !pvHas(mc.Tiers, t) {
					mc.Tiers = append(mc.Tiers, t)
				}
			}
		}
		m[x.Ref] = mc
	}
}

// ---------- refresh ----------

// fcFetch reads the published catalog (replaced in tests).
var fcFetch = func(ctx context.Context) ([]byte, error) { return pfHTTPGet(ctx, fcURL, fcMaxSize) }

// fcUpdate fetches the catalog and saves it when valid and newer. The file is
// touched on every good answer: its date is when we last asked.
func fcUpdate(ctx context.Context) (changed bool, err error) {
	b, err := fcFetch(ctx)
	if err != nil {
		return false, err
	}
	got, err := fcParse(b)
	if err != nil {
		return false, err
	}
	changed = got.Updated > fcGet().Updated
	if err := os.MkdirAll(dataDir(), 0o700); err != nil {
		return false, err
	}
	if err := writeFileAtomic(fcPath(), b, 0o600); err != nil {
		return false, err
	}
	fcMu.Lock()
	fcCur = nil
	fcMu.Unlock()
	return changed, nil
}

var fcLastTry atomic.Int64

// fcRefresh updates the catalog in the background when the local copy is
// older than age. JAZZ_NO_UPDATE_CHECK=1 turns it off, like the version check.
func fcRefresh(age time.Duration) {
	if os.Getenv("JAZZ_NO_UPDATE_CHECK") != "" || fcFetch == nil {
		return
	}
	if fi, err := os.Stat(fcPath()); err == nil && time.Since(fi.ModTime()) < age {
		return
	}
	now := time.Now().Unix()
	if last := fcLastTry.Load(); now-last < 600 || !fcLastTry.CompareAndSwap(last, now) {
		return
	}
	safeGo(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		changed, err := fcUpdate(ctx)
		dbg("freecat", map[string]any{"changed": changed, "err": fmt.Sprint(err)})
	})
}
