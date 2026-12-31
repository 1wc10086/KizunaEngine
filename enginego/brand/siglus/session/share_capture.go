// SPDX-License-Identifier: MPL-2.0

package session

import (
	"encoding/json"
	"path/filepath"

	"kizuna/enginego/core"
)

func (h *hostBridge) materializeTweetCapture() {
	h.forms.captureForTweet = false
	capture := h.captureFrameRGBA(false, 0, 0)
	h.forms.tweetImage = capture
	if capture == nil || h.s.gameexe == nil {
		return
	}
	name, _ := h.s.gameexe.GetUnquoted("TWITTER.OVERLAP_IMAGE")
	if name == "" {
		return
	}
	frame, ok := h.s.decodeGalleryImageLocked(name)
	if !ok || frame.Width <= 0 || frame.Height <= 0 || len(frame.Pixels) < frame.Width*frame.Height*4 {
		return
	}
	// The gallery decoder returns BGRA. Resize before blending the overlay
	// into the capture's opaque RGBA pixels at the logical screen size.
	overlay := resizeRGBA(&capturedImage{w: frame.Width, h: frame.Height, rgba: frame.Pixels}, capture.w, capture.h)
	for i := 0; i+3 < len(capture.rgba); i += 4 {
		a := int(overlay.rgba[i+3])
		for c := 0; c < 3; c++ {
			capture.rgba[i+c] = byte((int(overlay.rgba[i+2-c])*a + int(capture.rgba[i+c])*(255-a) + 127)/255)
		}
		capture.rgba[i+3] = 255
	}
}

func (h *hostBridge) openTweetShare() {
	if h.forms.tweetImage == nil {
		core.Logf("siglus: SYSCOM.OPEN_TWEET_DIALOG has no capture")
		return
	}
	path := filepath.Join(h.s.saveDir(), "tweet.png")
	if err := writePNG(path, h.forms.tweetImage); err != nil {
		core.Logf("siglus: write share capture: %v", err)
		return
	}
	message := ""
	if h.s.gameexe != nil {
		message, _ = h.s.gameexe.GetUnquoted("TWITTER.INITIAL_TWEET_TEXT")
	}
	request, err := json.Marshal(struct {
		Path string `json:"path"`
		Text string `json:"text"`
	}{path, message})
	if err == nil {
		h.requestHost("share:" + string(request))
	}
}
