package creation_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/StephenQiu30/apelles/backend/internal/creation/adapter/cos"
	"github.com/StephenQiu30/apelles/backend/internal/creation/application"
	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
)

func TestCOSPlaybackRange(t *testing.T) {
	accepted := make(chan bool, 3)
	tlsServer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		valid := r.Header.Get("Range") == "bytes=2-5" && r.URL.Query().Get("versionId") == "immutable" && r.Header.Get("Authorization") != ""
		accepted <- valid
		w.Header().Set("x-cos-version-id", "immutable")
		w.Header().Set("Content-Type", "video/mp4")
		if r.URL.Path == "/whole" {
			w.Write([]byte("0123456789"))
			return
		}
		value := "bytes 2-5/10"
		if r.URL.Path == "/wrong" {
			value = "bytes 1-4/10"
		}
		w.Header().Set("Content-Range", value)
		w.WriteHeader(206)
		w.Write([]byte("2345"))
	}))
	defer tlsServer.Close()
	// Local TLS only, through the real SDK signing and GET transport.
	old := http.DefaultTransport
	http.DefaultTransport = tlsServer.Client().Transport
	defer func() { http.DefaultTransport = old }()
	storage, err := cos.NewStorage(tlsServer.URL, "isolated", "local-only", "")
	if err != nil {
		t.Fatal(err)
	}
	d := application.NewDelivery(nil, storage, nil)
	for _, key := range []string{"good", "whole", "wrong"} {
		obj, partial, err := d.OpenPlayback(t.Context(), domain.AssetObject{Key: key, Version: "immutable", Size: 10}, &application.ByteRange{First: 2, Last: 5})
		if key == "good" {
			if err != nil || !partial {
				t.Fatal(err)
			}
			data, err := io.ReadAll(obj.Body)
			obj.Body.Close()
			if err != nil || string(data) != "2345" {
				t.Fatal(string(data), err)
			}
		} else if err == nil {
			obj.Body.Close()
			t.Fatal("accepted mismatched provider range")
		}
		if !<-accepted {
			t.Fatal("SDK did not request signed range/version")
		}
	}
}
