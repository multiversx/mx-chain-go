package softwareVersion

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestNewStableTagProvider(t *testing.T) {
	t.Parallel()

	stp := NewStableTagProvider("location")
	assert.NotNil(t, stp)
}

func TestStableTagProvider_FetchTagVersion(t *testing.T) {
	t.Parallel()

	t.Run("get failure should error", func(t *testing.T) {
		t.Parallel()

		stp := NewStableTagProvider("invalid location")
		version, err := stp.FetchTagVersion()
		assert.Error(t, err)
		assert.Empty(t, version)
	})
	t.Run("unmarshal failure should error", func(t *testing.T) {
		t.Parallel()

		handlerWasCalled := false
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			handlerWasCalled = true
			_, err := w.Write([]byte("invalid data to unmarshal"))
			assert.NoError(t, err)
		}))
		defer ts.Close()

		stp := NewStableTagProvider(ts.URL)
		version, err := stp.FetchTagVersion()
		assert.Error(t, err)
		assert.Empty(t, version)

		assert.True(t, handlerWasCalled)
	})
	t.Run("non 200 status code should error", func(t *testing.T) {
		t.Parallel()

		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"tag_name":"1.0.0"}`))
		}))
		defer ts.Close()

		stp := NewStableTagProvider(ts.URL)
		version, err := stp.FetchTagVersion()
		assert.ErrorIs(t, err, errUnexpectedStatusCode)
		assert.Empty(t, version)
	})
	t.Run("too large response should error", func(t *testing.T) {
		t.Parallel()

		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"tag_name":"1.0.0","body":"`))
			_, _ = w.Write(bytes.Repeat([]byte("a"), 100))
			_, _ = w.Write([]byte(`"}`))
		}))
		defer ts.Close()

		stp := NewStableTagProvider(ts.URL)
		stp.maxResponseSize = 50
		version, err := stp.FetchTagVersion()
		assert.ErrorIs(t, err, errResponseTooLarge)
		assert.Empty(t, version)
	})
	t.Run("response of exactly the maximum size should work", func(t *testing.T) {
		t.Parallel()

		response := []byte(`{"tag_name":"1.0.0"}`)
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(response)
		}))
		defer ts.Close()

		stp := NewStableTagProvider(ts.URL)
		stp.maxResponseSize = int64(len(response))
		version, err := stp.FetchTagVersion()
		assert.NoError(t, err)
		assert.Equal(t, "1.0.0", version)
	})
	t.Run("server not responding in time should error", func(t *testing.T) {
		t.Parallel()

		release := make(chan struct{})
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			<-release
		}))
		defer ts.Close()
		defer close(release)

		stp := NewStableTagProvider(ts.URL)
		stp.httpClient.Timeout = 100 * time.Millisecond
		start := time.Now()
		version, err := stp.FetchTagVersion()
		assert.Error(t, err)
		assert.Empty(t, version)
		assert.Less(t, time.Since(start), 5*time.Second)
	})
	t.Run("should work", func(t *testing.T) {
		t.Parallel()

		providedTagVersion := &tagVersion{
			TagVersion: "1.0.0",
		}
		providedTagBytes, _ := json.Marshal(providedTagVersion)
		handlerWasCalled := false
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			handlerWasCalled = true
			_, err := w.Write(providedTagBytes)
			assert.NoError(t, err)
		}))
		defer ts.Close()

		stp := NewStableTagProvider(ts.URL)
		version, err := stp.FetchTagVersion()
		assert.NoError(t, err)
		assert.Equal(t, providedTagVersion.TagVersion, version)

		assert.True(t, handlerWasCalled)
	})
}

func TestStableTagProvider_IsInterfaceNil(t *testing.T) {
	t.Parallel()

	var stp *stableTagProvider
	assert.True(t, stp.IsInterfaceNil())

	stp = NewStableTagProvider("location")
	assert.False(t, stp.IsInterfaceNil())
}
