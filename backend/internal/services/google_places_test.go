package services

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type placesStubTransport string

func (body placesStubTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: http.StatusOK, Header: http.Header{}, Request: req,
		Body: io.NopCloser(strings.NewReader(string(body))),
	}, nil
}

func TestSearchBusinesses_NoMatchesIsAnEmptyListNotAnError(t *testing.T) {
	original := placesHTTPClient
	t.Cleanup(func() { placesHTTPClient = original })

	placesHTTPClient = &http.Client{Transport: placesStubTransport(`{"results":[],"status":"ZERO_RESULTS"}`)}
	results, err := NewGooglePlacesService("key").SearchBusinesses("nowhere")
	require.NoError(t, err)
	require.NotNil(t, results, "the client reads results.length")
	require.Empty(t, results)

	placesHTTPClient = &http.Client{Transport: placesStubTransport(`{"results":[],"status":"REQUEST_DENIED"}`)}
	_, err = NewGooglePlacesService("key").SearchBusinesses("nowhere")
	require.Error(t, err)
}
