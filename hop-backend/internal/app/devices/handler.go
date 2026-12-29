// Package devices serves the owner's devices (03-client-execution.md,
// "Devices"): adding one when the owner signs in on it (decision 40), the
// list, Rename, the "Answer requests" switch and Remove.
package devices

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/conscience-ai/netlayer/internal/app/auth"
	"github.com/conscience-ai/netlayer/internal/app/repository"
	"github.com/conscience-ai/netlayer/internal/app/requests"
	"github.com/conscience-ai/netlayer/internal/app/wire"
)

// TokenPrefix starts every device credential.
const TokenPrefix = "hopd_"

// HashToken is how a device credential is kept and looked up: SHA-256 hex.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// Handler serves /api/v1/devices and its routes.
type Handler struct {
	devices repository.DeviceRepository
	added   *auth.Attempts // the tokens of device sign ins that added their device
}

func NewHandler(devices repository.DeviceRepository) *Handler {
	return &Handler{devices: devices, added: auth.NewAttempts(1, auth.AddDeviceTTL)}
}

// Wire is a device as the owner's API shows it.
func Wire(d *repository.Device) wire.Device {
	return wire.Device{ID: d.ID, Ident: d.Ident, Name: d.Name, Online: d.Online, LastSeen: requests.StampOf(d.LastSeen),
		AnswerRequests: d.AnswerRequests, Agents: d.Agents, Resources: d.Resources, ResourcesOn: d.ResourcesOn,
		LastRequestAt: requests.StampOf(d.LastRequestAt), CreatedAt: requests.Stamp(d.CreatedAt)}
}

// CleanName is a device name: trimmed, 1 to 60 characters, no control
// characters; ok is false otherwise.
func CleanName(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if n := utf8.RuneCountInString(s); n < 1 || n > 60 || strings.ContainsFunc(s, unicode.IsControl) {
		return "", false
	}
	return s, true
}

const nameRule = "name must be 1-60 characters"

// Devices handles GET and POST /api/v1/devices.
func (h *Handler) Devices(w http.ResponseWriter, r *http.Request) {
	id, _ := auth.IdentityFromContext(r.Context())
	if r.Method == http.MethodGet {
		list, err := h.devices.List(id.UserID)
		if err != nil {
			requests.Internal(w, "devices handler", err)
			return
		}
		out := []wire.Device{}
		for _, d := range list {
			out = append(out, Wire(d))
		}
		joined, err := h.devices.Joined(id.UserID)
		if err != nil {
			requests.Internal(w, "devices handler", err)
			return
		}
		type item struct {
			ID        string `json:"id"`
			Name      string `json:"name"`
			CreatedAt string `json:"created_at"`
			Removed   bool   `json:"removed"`
		}
		lately := []item{}
		for _, d := range joined {
			lately = append(lately, item{d.ID, d.Name, requests.Stamp(d.CreatedAt), d.Removed})
		}
		requests.WriteJSON(w, map[string]any{"devices": out, "joined": lately})
		return
	}
	h.register(w, r, id)
}

// register is POST /api/v1/devices, with a web session, or with the token of an
// approved device sign in, which adds one device: the device credential is
// shown this once (4.1). A device_id of the caller's that is
// not removed signs that device in again; any other adds a new device, and
// never says whether the id is someone else's.
func (h *Handler) register(w http.ResponseWriter, r *http.Request, id *auth.Identity) {
	if id.DeviceID != "" {
		http.Error(w, "sign in with a web session to add a device", http.StatusForbidden)
		return
	}
	var req wire.RegisterDeviceRequest
	if !body(w, r, &req) {
		return
	}
	name, ok := CleanName(req.Name)
	if !ok {
		http.Error(w, nameRule, http.StatusBadRequest)
		return
	}
	if id.AddToken != "" && !h.added.Take(id.AddToken) {
		http.Error(w, "this sign in is used up; start it again", http.StatusForbidden)
		return
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		requests.Internal(w, "devices handler", err)
		return
	}
	token := TokenPrefix + hex.EncodeToString(b)
	d, err := h.devices.Renew(id.UserID, req.DeviceID, HashToken(token))
	if errors.Is(err, repository.ErrNotFound) {
		d, err = h.devices.Create(id.UserID, id.Username, name, HashToken(token))
	}
	if errors.Is(err, repository.ErrTooManyDevices) {
		http.Error(w, "you have 20 devices; remove one first", http.StatusConflict)
		return
	}
	if err != nil {
		requests.Internal(w, "devices handler", err)
		return
	}
	requests.WriteJSON(w, wire.RegisterDeviceResponse{Device: Wire(d), Token: token})
}

// body reads a JSON body into v, or answers 400.
func body(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return false
	}
	return true
}

// answer writes the device after a change, or the change's error.
func (h *Handler) answer(w http.ResponseWriter, owner, id string, err error) {
	if err == nil {
		var d *repository.Device
		if d, err = h.devices.Get(owner, id); err == nil {
			requests.WriteJSON(w, Wire(d))
			return
		}
	}
	if errors.Is(err, repository.ErrNotFound) {
		http.Error(w, "device not found", http.StatusNotFound)
		return
	}
	requests.Internal(w, "devices handler", err)
}

// Rename handles POST /api/v1/devices/rename: the shown name only.
func (h *Handler) Rename(w http.ResponseWriter, r *http.Request) {
	me, _ := auth.IdentityFromContext(r.Context())
	var b struct{ ID, Name string }
	if !body(w, r, &b) {
		return
	}
	name, ok := CleanName(b.Name)
	if !ok {
		http.Error(w, nameRule, http.StatusBadRequest)
		return
	}
	h.answer(w, me.UserID, b.ID, h.devices.Rename(me.UserID, b.ID, name))
}

// Switch handles POST /api/v1/devices/switch: "Answer requests".
func (h *Handler) Switch(w http.ResponseWriter, r *http.Request) {
	me, _ := auth.IdentityFromContext(r.Context())
	var b struct {
		ID string
		On bool
	}
	if !body(w, r, &b) {
		return
	}
	h.answer(w, me.UserID, b.ID, h.devices.Switch(me.UserID, b.ID, b.On))
}

// Remove handles POST /api/v1/devices/remove. Nothing on the device is
// deleted.
func (h *Handler) Remove(w http.ResponseWriter, r *http.Request) {
	me, _ := auth.IdentityFromContext(r.Context())
	var b struct{ ID string }
	if !body(w, r, &b) {
		return
	}
	err := h.devices.Remove(me.UserID, b.ID)
	if errors.Is(err, repository.ErrNotFound) {
		http.Error(w, "device not found", http.StatusNotFound)
		return
	}
	if err != nil {
		requests.Internal(w, "devices handler", err)
		return
	}
	requests.WriteJSON(w, map[string]string{"status": "removed"})
}
