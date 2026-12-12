package memoexport

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSafeFilename(t *testing.T) {
	cases := map[string]string{
		`图片<1>?*|".jpg`:        "图片_1_____.jpg",
		"whiteboard photo.jpg": "whiteboard photo.jpg",
		"../../etc/passwd":     "_.._etc_passwd",
		"a:b\\c/d.txt":         "a_b_c_d.txt",
		"CON.txt":              "_CON.txt",
		"CON .txt":             "_CON .txt",
		"lpt9":                 "_lpt9",
		" .hidden. ":           "hidden",
		"":                     "file",
		"...":                  "file",
		"résumé.pdf":           "résumé.pdf",
		"tab\there":            "tab_here",
	}
	for input, want := range cases {
		require.Equal(t, want, SafeFilename(input), input)
	}
}

func TestValidateEntryName(t *testing.T) {
	require.NoError(t, ValidateEntryName("memos/a.md"))
	require.NoError(t, ValidateEntryName("attachments/x/a..b.jpg"))
	require.NoError(t, ValidateEntryName("attachments/x/résumé.pdf"))
	for _, bad := range []string{"", "/a", "a/", "a//b", "./a", "a/./b", "../a", "a/..", `a\b`, "a:b", "a\x00b", "a\x1fb", "\xff"} {
		require.Error(t, ValidateEntryName(bad), bad)
	}
}
