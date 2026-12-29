// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package webrtc_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	pionwebrtc "github.com/pion/webrtc/v4"
	"github.com/stretchr/testify/require"

	"github.com/plurano/golusoris/realtime/webrtc"
)

func TestSignaler_Answer_dataChannelRoundtrip(t *testing.T) {
	t.Parallel()
	received := make(chan string, 1)
	api := loopbackAPI()
	s := webrtc.NewSignaler(webrtc.Options{
		API: api,
		OnConnect: func(pc *pionwebrtc.PeerConnection) {
			pc.OnDataChannel(func(dc *pionwebrtc.DataChannel) {
				dc.OnMessage(func(msg pionwebrtc.DataChannelMessage) {
					received <- string(msg.Data)
				})
			})
		},
	})

	// Build a browser-side offerer with a pre-negotiated data channel.
	offerPC, err := api.NewPeerConnection(pionwebrtc.Configuration{})
	require.NoError(t, err)
	defer func() { _ = offerPC.Close() }()

	dc, err := offerPC.CreateDataChannel("chat", nil)
	require.NoError(t, err)

	open := make(chan struct{})
	dc.OnOpen(func() { close(open) })

	offer, err := offerPC.CreateOffer(nil)
	require.NoError(t, err)
	gather := pionwebrtc.GatheringCompletePromise(offerPC)
	require.NoError(t, offerPC.SetLocalDescription(offer))
	<-gather
	requireLoopbackHostCandidates(t, offerPC.LocalDescription().SDP)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	answer, answerPC, err := s.Answer(ctx, offerPC.LocalDescription().SDP)
	require.NoError(t, err)
	defer func() { _ = answerPC.Close() }()
	requireLoopbackHostCandidates(t, answer)

	require.NoError(t, offerPC.SetRemoteDescription(pionwebrtc.SessionDescription{
		Type: pionwebrtc.SDPTypeAnswer,
		SDP:  answer,
	}))

	select {
	case <-open:
	case <-time.After(5 * time.Second):
		t.Fatal("datachannel never opened")
	}

	require.NoError(t, dc.SendText("hello webrtc"))
	select {
	case got := <-received:
		require.Equal(t, "hello webrtc", got)
	case <-time.After(5 * time.Second):
		t.Fatal("message never arrived")
	}
}

func TestSignaler_Handler_methodNotAllowed(t *testing.T) {
	t.Parallel()
	s := webrtc.NewSignaler(webrtc.Options{})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/whip", http.NoBody)
	s.Handler().ServeHTTP(rec, req)
	require.Equal(t, http.StatusMethodNotAllowed, rec.Code)
}

func TestSignaler_Handler_rejectsWrongContentType(t *testing.T) {
	t.Parallel()
	s := webrtc.NewSignaler(webrtc.Options{})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/whip", strings.NewReader("x"))
	req.Header.Set("Content-Type", "application/json")
	s.Handler().ServeHTTP(rec, req)
	require.Equal(t, http.StatusUnsupportedMediaType, rec.Code)
}

func TestSignaler_Handler_rejectsMissingContentType(t *testing.T) {
	t.Parallel()
	s := webrtc.NewSignaler(webrtc.Options{})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/whip", strings.NewReader("v=0\r\n"))
	s.Handler().ServeHTTP(rec, req)
	require.Equal(t, http.StatusUnsupportedMediaType, rec.Code)
}

func TestSignaler_Handler_rejectsEmptyBody(t *testing.T) {
	t.Parallel()
	s := webrtc.NewSignaler(webrtc.Options{})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/whip", http.NoBody)
	req.Header.Set("Content-Type", "application/sdp")
	s.Handler().ServeHTTP(rec, req)
	require.Equal(t, http.StatusBadRequest, rec.Code)
}

// TestSignaler_Handler_negotiationFailure proves a request that clears
// validation and body-reading but fails inside Answer (here: an
// unparseable ICE server URL, rejected before any PeerConnection is
// created) is reported as a negotiation failure (400), distinct from the
// empty-body (also 400) and method/content-type cases above.
func TestSignaler_Handler_negotiationFailure(t *testing.T) {
	t.Parallel()
	s := webrtc.NewSignaler(webrtc.Options{
		ICEServers: []pionwebrtc.ICEServer{{URLs: []string{"not-a-valid-ice-url"}}},
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/whip", strings.NewReader("v=0\r\n"))
	req.Header.Set("Content-Type", "application/sdp")
	s.Handler().ServeHTTP(rec, req)
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Contains(t, rec.Body.String(), "negotiation failed")
}

func TestSignaler_Handler_endToEnd(t *testing.T) {
	t.Parallel()
	// Spin up the Signaler's HTTP handler, POST an offer, validate the
	// answer is valid SDP.
	got := make(chan struct{}, 1)
	var once sync.Once
	api := loopbackAPI()
	s := webrtc.NewSignaler(webrtc.Options{
		API: api,
		OnConnect: func(pc *pionwebrtc.PeerConnection) {
			pc.OnDataChannel(func(*pionwebrtc.DataChannel) {
				once.Do(func() { got <- struct{}{} })
			})
		},
	})
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	offerPC, err := api.NewPeerConnection(pionwebrtc.Configuration{})
	require.NoError(t, err)
	defer func() { _ = offerPC.Close() }()
	_, err = offerPC.CreateDataChannel("chat", nil)
	require.NoError(t, err)
	offer, err := offerPC.CreateOffer(nil)
	require.NoError(t, err)
	gather := pionwebrtc.GatheringCompletePromise(offerPC)
	require.NoError(t, offerPC.SetLocalDescription(offer))
	<-gather
	requireLoopbackHostCandidates(t, offerPC.LocalDescription().SDP)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL, strings.NewReader(offerPC.LocalDescription().SDP))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/sdp")
	resp, err := srv.Client().Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	require.Equal(t, http.StatusCreated, resp.StatusCode)
	require.Equal(t, "application/sdp", resp.Header.Get("Content-Type"))
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Contains(t, string(body), "v=0")
	requireLoopbackHostCandidates(t, string(body))
}

func loopbackAPI() *pionwebrtc.API {
	var settingEngine pionwebrtc.SettingEngine
	settingEngine.SetIncludeLoopbackCandidate(true)
	settingEngine.SetIPFilter(func(ip net.IP) bool { return ip.IsLoopback() })
	settingEngine.SetNetworkTypes([]pionwebrtc.NetworkType{pionwebrtc.NetworkTypeUDP4})
	return pionwebrtc.NewAPI(pionwebrtc.WithSettingEngine(settingEngine))
}

func requireLoopbackHostCandidates(t *testing.T, sessionDescription string) {
	t.Helper()
	hostCandidates := 0
	for line := range strings.SplitSeq(sessionDescription, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 8 || !strings.HasPrefix(fields[0], "a=candidate:") || fields[7] != "host" {
			continue
		}
		hostCandidates++
		ip := net.ParseIP(fields[4])
		require.NotNil(t, ip, "host candidate address %q is not an IP", fields[4])
		require.True(t, ip.IsLoopback(), "host candidate %s is not loopback", ip)
	}
	require.Positive(t, hostCandidates, "SDP has no host candidates")
}
