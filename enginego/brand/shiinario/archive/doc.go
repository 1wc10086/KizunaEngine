// Package archive reads ShiinaRio / Grand†CROSS WAR/WARC archives and resolves
// their per-game encryption schemes.
//
// It is a pure-Go port of OpenShiina's runtime archive layer
// (native/src/archives: WarcOpener, WarcRangeDecoder, EncryptionScheme,
// Decoder and FormatManager), which itself follows GARbro's ShiinaRio formats.
// OpenShiina is GPL-3.0-or-later; see LICENSE and NOTICE.md in this directory.
//
// The supported versions are WARC 1.0 through 1.7:
//
//   - 1.0: Forest layout, 0x18-byte records, FE/E5-XORed index, optional Ylz.
//   - 1.1: clear 16-byte-name index, no content keys.
//   - 1.2-1.6: offset-XORed index range-coded over 257 symbols.
//   - 1.7: offset-XORed + version-padded zlib index.
//
// Typical use:
//
//	archive.EnsureDefaultManager()           // installs embedded Formats.Json
//	a, err := archive.OpenAuto(path)          // resolve scheme + open the file
//	b, err := a.Read("SCRIPT.SCR")
//	a.Close()
//
// The archive layer does not parse scripts, images or audio; it only returns
// the decrypted, unpacked bytes and the entry metadata the session layer needs.
package archive
