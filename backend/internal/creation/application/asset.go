package application

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
	"github.com/gabriel-vasile/mimetype"
)

// ErrAssetInput indicates invalid file declarations or incomplete rights metadata.
var ErrAssetInput = errors.New("invalid asset input")

// ErrAssetObject indicates the uploaded bytes or storage version cannot be registered.
var ErrAssetObject = errors.New("uploaded object does not match the declaration")

// ErrAssetConflict prevents changing the rights evidence of a registered upload.
var ErrAssetConflict = errors.New("upload already registered with different metadata")

// ErrAssetStorage indicates the private object store has not been configured.
var ErrAssetStorage = errors.New("asset storage unavailable")

// MaxAssetSize bounds a single pilot media file in bytes.
const MaxAssetSize = 10 << 20

// AssetStorage signs scoped uploads and reads the current or a pinned object version.
// Open returns a non-empty, immutable object version for both kinds of reads.
type AssetStorage interface {
	PresignUpload(context.Context, domain.AssetUpload) (string, map[string]string, error)
	Open(ctx context.Context, key, version string) (StoredAsset, error)
}

// StoredAsset holds provider metadata and the response body for a single GET.
type StoredAsset struct {
	Version, ContentType string
	Size                 int64
	Body                 io.ReadCloser
}

// AssetStore enforces current workspace, IP and use permissions at the database boundary.
type AssetStore interface {
	Get(context.Context, domain.WorkspaceActor, string) (domain.IP, error)
	CreateAssetUpload(context.Context, domain.WorkspaceActor, string, domain.AssetUpload) error
	AssetUpload(context.Context, domain.WorkspaceActor, string, string) (domain.AssetUpload, *domain.AssetVersion, error)
	RegisterAsset(context.Context, domain.WorkspaceActor, string, string, string, domain.AssetRights) (domain.AssetVersion, error)
	ListAssets(context.Context, domain.WorkspaceActor, string) ([]domain.AssetVersion, error)
	GetAsset(context.Context, domain.WorkspaceActor, string, string) (domain.AssetVersion, error)
	AssetObject(context.Context, domain.WorkspaceActor, string, string, string) (domain.AssetObject, error)
}

// Assets manages fixed object versions and their source records.
type Assets struct {
	store   AssetStore
	storage AssetStorage
}

// NewAssets connects private object storage to the creation ledger.
func NewAssets(store AssetStore, storage AssetStorage) *Assets { return &Assets{store, storage} }

// UploadTicket is the credential for one direct PUT of the declared file.
type UploadTicket struct {
	UploadID  string            `json:"uploadId" binding:"required"`
	UploadURL string            `json:"uploadUrl" binding:"required"`
	Headers   map[string]string `json:"headers" binding:"required"`
	ExpiresAt time.Time         `json:"expiresAt" binding:"required"`
}

// BeginAssetUpload binds the signed key to the current workspace, IP and file.
func (a *Assets) BeginAssetUpload(ctx context.Context, actor domain.WorkspaceActor, ipID string, file domain.AssetFile) (UploadTicket, error) {
	file.Title = strings.TrimSpace(file.Title)
	file.SHA256 = strings.ToLower(file.SHA256)
	digest, err := hex.DecodeString(file.SHA256)
	if err != nil || len(digest) != sha256.Size || file.Size <= 0 || file.Size > MaxAssetSize || !validAssetText(file.Title, 160) {
		return UploadTicket{}, ErrAssetInput
	}
	switch file.ContentType {
	case "image/jpeg", "image/png", "image/webp", "audio/wav", "audio/mpeg":
	default:
		return UploadTicket{}, ErrAssetInput
	}
	if _, err := a.store.Get(ctx, actor, ipID); err != nil {
		return UploadTicket{}, err
	}
	if a.storage == nil {
		return UploadTicket{}, ErrAssetStorage
	}
	id := rand.Text()
	// Encoding each identifier as one segment also confines non-UUID workspace names.
	key := "studio/" + base64.RawURLEncoding.EncodeToString([]byte(actor.WorkspaceID)) + "/" + base64.RawURLEncoding.EncodeToString([]byte(ipID)) + "/" + id
	upload := domain.AssetUpload{ID: id, ObjectKey: key, ExpiresAt: time.Now().UTC().Add(10 * time.Minute), AssetFile: file}
	url, headers, err := a.storage.PresignUpload(ctx, upload)
	if err != nil {
		return UploadTicket{}, err
	}
	if err := a.store.CreateAssetUpload(ctx, actor, ipID, upload); err != nil {
		return UploadTicket{}, err
	}
	return UploadTicket{id, url, headers, upload.ExpiresAt}, nil
}

func validAssetText(value string, max int) bool {
	return value != "" && !strings.ContainsRune(value, '\x00') && utf8.RuneCountInString(value) <= max
}

// RegisterAsset verifies the observed object version, media signature and full-file digest.
func (a *Assets) RegisterAsset(ctx context.Context, actor domain.WorkspaceActor, ipID, uploadID string, rights domain.AssetRights) (domain.AssetVersion, error) {
	rights.Source = strings.TrimSpace(rights.Source)
	rights.Credit = strings.TrimSpace(rights.Credit)
	rights.Scope = strings.TrimSpace(rights.Scope)
	if !validAssetText(rights.Source, 2000) || !validAssetText(rights.Credit, 500) || !validAssetText(rights.Scope, 2000) {
		return domain.AssetVersion{}, ErrAssetInput
	}
	upload, existing, err := a.store.AssetUpload(ctx, actor, ipID, uploadID)
	if err != nil {
		return domain.AssetVersion{}, err
	}
	if existing != nil {
		if existing.AssetRights != rights {
			return domain.AssetVersion{}, ErrAssetConflict
		}
		return *existing, nil
	}
	if !time.Now().Before(upload.ExpiresAt) {
		return domain.AssetVersion{}, ErrAssetObject
	}
	if a.storage == nil {
		return domain.AssetVersion{}, ErrAssetStorage
	}
	object, err := a.storage.Open(ctx, upload.ObjectKey, "")
	if err != nil {
		return domain.AssetVersion{}, err
	}
	defer object.Body.Close()
	if object.Version == "" || object.Version == "null" || object.Size != upload.Size || object.ContentType != upload.ContentType {
		return domain.AssetVersion{}, ErrAssetObject
	}
	data := bufio.NewReader(io.LimitReader(object.Body, upload.Size+1))
	prefix, err := data.Peek(int(min(upload.Size, 512)))
	if err != nil || !assetSignatureMatches(prefix, upload.ContentType) {
		return domain.AssetVersion{}, ErrAssetObject
	}
	hash := sha256.New()
	n, err := io.Copy(hash, data)
	if err != nil {
		return domain.AssetVersion{}, err
	}
	if n != upload.Size || hex.EncodeToString(hash.Sum(nil)) != upload.SHA256 {
		return domain.AssetVersion{}, ErrAssetObject
	}
	return a.store.RegisterAsset(ctx, actor, ipID, uploadID, object.Version, rights)
}

// ListAssets returns the member-visible records for one IP.
func (a *Assets) ListAssets(ctx context.Context, actor domain.WorkspaceActor, ipID string) ([]domain.AssetVersion, error) {
	return a.store.ListAssets(ctx, actor, ipID)
}

// GetAsset reads the rights metadata for a visible version.
func (a *Assets) GetAsset(ctx context.Context, actor domain.WorkspaceActor, ipID, versionID string) (domain.AssetVersion, error) {
	return a.store.GetAsset(ctx, actor, ipID, versionID)
}

// Read opens exactly the stored version after checking the requested use.
func (a *Assets) Read(ctx context.Context, actor domain.WorkspaceActor, ipID, versionID, purpose string) (domain.AssetObject, io.ReadCloser, error) {
	if purpose != "browse" && purpose != "download" {
		return domain.AssetObject{}, nil, ErrAssetInput
	}
	ref, err := a.store.AssetObject(ctx, actor, ipID, versionID, purpose)
	if err != nil {
		return domain.AssetObject{}, nil, err
	}
	if a.storage == nil {
		return domain.AssetObject{}, nil, ErrAssetStorage
	}
	object, err := a.storage.Open(ctx, ref.Key, ref.Version)
	if err != nil {
		return domain.AssetObject{}, nil, err
	}
	if object.Version != ref.Version || object.Size != ref.Size || object.ContentType != ref.ContentType {
		object.Body.Close()
		return domain.AssetObject{}, nil, ErrAssetObject
	}
	return ref, object.Body, nil
}

// Browsers use audio/wav; the signature detector uses the historical x-wav type.
func assetSignatureMatches(prefix []byte, contentType string) bool {
	mime := mimetype.Detect(prefix)
	return mime.Is(contentType) || contentType == "audio/wav" && mime.Is("audio/x-wav")
}
