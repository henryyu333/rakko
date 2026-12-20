package platform

// The process-wide text recognition lock.

import "sync"

// recognizeMu serializes every text-recognition request: the OCR index's
// single-worker rule only covers the paths that go through it, while the
// Word converter and the screenshot's recognize action call the recognizer
// directly. One Vision job — model load included — at a time.
var recognizeMu sync.Mutex

// recognizeTextFn is recognizeText behind the lock. Tests replace it to see
// that two callers never overlap; production never changes it.
var recognizeTextFn = recognizeText

// RecognizeText runs the platform's text recognition on the upright image at
// src and returns the recognized lines in reading order. At most one request
// runs at a time across the app.
func RecognizeText(src string) (lines []string, err error) {
	recognizeMu.Lock()
	defer recognizeMu.Unlock()
	return recognizeTextFn(src)
}

// NormalizeLines maps recognized lines to ordinary characters (Vision can
// return CJK compatibility forms such as 「⼯」 for 「工」).
func NormalizeLines(lines []string) []string {
	for i, l := range lines {
		lines[i] = NormalizeText(l)
	}
	return lines
}
