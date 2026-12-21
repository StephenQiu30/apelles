package creation

import (
	"os"

	"github.com/StephenQiu30/apelles/backend/internal/creation/adapter/cos"
	"github.com/StephenQiu30/apelles/backend/internal/creation/application"
)

// AssetStorage supplies private, version-specific object reads for studio assets.
type AssetStorage = application.AssetStorage

// LoadAssetStorage enables uploads when a deployment configures its COS bucket.
func LoadAssetStorage() (AssetStorage, error) {
	bucket, id, key, token := os.Getenv("COS_BUCKET_URL"), os.Getenv("COS_SECRET_ID"), os.Getenv("COS_SECRET_KEY"), os.Getenv("COS_SESSION_TOKEN")
	if bucket == "" && id == "" && key == "" && token == "" {
		return nil, nil
	}
	storage, err := cos.NewStorage(bucket, id, key, token)
	if err != nil {
		return nil, err
	}
	return storage, nil
}
