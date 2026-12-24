package events

import (
	"context"
	"net"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// An open dashboard must not hold http.Server.Shutdown until its deadline.
func TestServerShutdownEndsOpenSSEStreams(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupSSEHandlerTestDB(t)
	business := createSSETestBusiness(t)
	t.Cleanup(ResetStreamsForTest)

	r := gin.New()
	r.GET("/businesses/:id/events", func(c *gin.Context) {
		c.Set("token_type", "staff")
		c.Set("staff_business_id", business.ID)
		SSEHandler(c)
	})
	srv := &http.Server{Handler: r}
	srv.RegisterOnShutdown(CloseStreams)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })

	resp, err := http.Get("http://" + ln.Addr().String() + "/businesses/" + strconv.Itoa(int(business.ID)) + "/events")
	require.NoError(t, err)
	defer resp.Body.Close()
	_, err = resp.Body.Read(make([]byte, 16)) // the stream is live
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, srv.Shutdown(ctx), "shutdown must not wait for the stream")
}
