package softwareVersion

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

const (
	// fetchTimeout bounds the whole request, including reading the response body
	fetchTimeout = 30 * time.Second
	// maxResponseSize bounds the response body; the latest release JSON is in the order of tens of KB
	maxResponseSize = 1024 * 1024
)

type stableTagProvider struct {
	stableTagLocation string
	httpClient        *http.Client
	maxResponseSize   int64
}

// NewStableTagProvider returns a new instance of stableTagProvider
func NewStableTagProvider(stableTagLocation string) *stableTagProvider {
	return &stableTagProvider{
		stableTagLocation: stableTagLocation,
		httpClient:        &http.Client{Timeout: fetchTimeout},
		maxResponseSize:   maxResponseSize,
	}
}

// FetchTagVersion will call the provided URL and will fetch the software version
func (stp *stableTagProvider) FetchTagVersion() (string, error) {
	resp, err := stp.httpClient.Get(stp.stableTagLocation)
	if err != nil {
		return "", err
	}

	defer func() {
		err = resp.Body.Close()
		if err != nil {
			log.Debug(err.Error())
		}

		stp.httpClient.CloseIdleConnections()
	}()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%w: %d", errUnexpectedStatusCode, resp.StatusCode)
	}

	// read one extra byte so that an oversized response can be told apart from one of exactly the maximum size
	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, stp.maxResponseSize+1))
	if err != nil {
		return "", err
	}
	if int64(len(respBytes)) > stp.maxResponseSize {
		return "", fmt.Errorf("%w: limit %d bytes", errResponseTooLarge, stp.maxResponseSize)
	}

	var tag tagVersion
	if err = json.Unmarshal(respBytes, &tag); err != nil {
		return "", err
	}

	return tag.TagVersion, nil
}

// IsInterfaceNil returns true if there is no value under the interface
func (stp *stableTagProvider) IsInterfaceNil() bool {
	return stp == nil
}
