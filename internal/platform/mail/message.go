// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package mail

import (
	"bytes"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"strings"
	"time"
)

const crlf = "\r\n"

// buildMIME renders msg as an RFC 5322 message ready for an SMTP DATA
// command (or any backend that wants raw MIME). A body with only Text or
// only HTML becomes a single part; with both it becomes
// multipart/alternative.
//
// encodeQP picks the body transfer encoding: quoted-printable (true) for
// the 7-bit SMTP path, or raw 8bit (false) for the dev file backend — a
// readable .eml whose links aren't QP-escaped or soft-wrapped.
//
// now stamps the Date header and boundary delimits the alternative parts.
// Both are parameters — not time.Now() / a random boundary read inside —
// so the output is fully deterministic under test.
func buildMIME(msg Message, now time.Time, boundary string, encodeQP bool) []byte {
	var b strings.Builder

	writeHeader(&b, "From", msg.From.String())
	writeHeader(&b, "To", joinAddrs(msg.To))
	writeHeader(&b, "Subject", encodeHeaderWord(msg.Subject))
	writeHeader(&b, "Date", now.Format(time.RFC1123Z))
	writeHeader(&b, "MIME-Version", "1.0")

	hasText, hasHTML := strings.TrimSpace(msg.Text) != "", strings.TrimSpace(msg.HTML) != ""

	switch {
	case hasText && hasHTML:
		writeHeader(&b, "Content-Type", fmt.Sprintf("multipart/alternative; boundary=%q", boundary))
		b.WriteString(crlf)
		writePart(&b, boundary, "text/plain", msg.Text, encodeQP)
		writePart(&b, boundary, "text/html", msg.HTML, encodeQP)
		b.WriteString("--" + boundary + "--" + crlf)
	case hasHTML:
		writeBody(&b, "text/html", msg.HTML, encodeQP)
	default:
		writeBody(&b, "text/plain", msg.Text, encodeQP)
	}

	return []byte(b.String())
}

// writeBody emits the single-part content headers + the encoded body.
func writeBody(b *strings.Builder, contentType, body string, encodeQP bool) {
	writeHeader(b, "Content-Type", contentType+`; charset="utf-8"`)
	cte, out := encodeBody(body, encodeQP)
	writeHeader(b, "Content-Transfer-Encoding", cte)
	b.WriteString(crlf)
	b.WriteString(out)
}

// writePart emits one multipart/alternative section.
func writePart(b *strings.Builder, boundary, contentType, body string, encodeQP bool) {
	b.WriteString("--" + boundary + crlf)
	writeHeader(b, "Content-Type", contentType+`; charset="utf-8"`)
	cte, out := encodeBody(body, encodeQP)
	writeHeader(b, "Content-Transfer-Encoding", cte)
	b.WriteString(crlf)
	b.WriteString(out)
	b.WriteString(crlf)
}

// encodeBody returns the transfer encoding header value + the body in it.
func encodeBody(body string, encodeQP bool) (cte, out string) {
	if encodeQP {
		return "quoted-printable", qp(body)
	}
	return "8bit", normalizeCRLF(body)
}

func writeHeader(b *strings.Builder, key, value string) {
	b.WriteString(key)
	b.WriteString(": ")
	b.WriteString(value)
	b.WriteString(crlf)
}

func joinAddrs(addrs []Address) string {
	parts := make([]string, len(addrs))
	for i, a := range addrs {
		parts[i] = a.String()
	}
	return strings.Join(parts, ", ")
}

// encodeHeaderWord MIME-encodes a header value only when it carries
// non-ASCII bytes; pure-ASCII subjects pass through unchanged.
func encodeHeaderWord(s string) string {
	if isASCII(s) {
		return s
	}
	return mime.QEncoding.Encode("utf-8", s)
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// normalizeCRLF rewrites a body's line endings to CRLF so the output is
// independent of the source string's newlines (RFC 5322 wants CRLF).
func normalizeCRLF(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\n", crlf)
}

// qp quoted-printable encodes a body (CRLF-normalised first).
func qp(s string) string {
	var buf bytes.Buffer
	w := quotedprintable.NewWriter(&buf)
	_, _ = w.Write([]byte(normalizeCRLF(s)))
	_ = w.Close()
	return buf.String()
}
