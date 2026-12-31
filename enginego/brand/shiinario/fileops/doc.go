// Package fileops installs the ShiinaRio file, folder, size, archive and
// script save/load opcodes that the base runtime deliberately leaves to a
// family package.
//
// It ports the semantics of OpenShiina's ScnVm.Files.cpp (loose files,
// RIO.INI settings, open/read/close handles, delete and write), the 00CE
// background-load group, the old-engine flag-file save/load ops
// (0136/0138/0139/013A/013B), and the size/archive helpers of ScnVm.Misc.cpp,
// ScnVm.Engine250.cpp and ScnVm.OldEngines.cpp (0158 with the virtual-disc
// look-ahead, 0113 archive-specific existence, 0119 copy to a save folder,
// 012D rename).
//
// File names cross the Host boundary exactly as the scripts wrote them:
// CP932 bytes, Windows separators and arbitrary case. Case comparisons use
// OpenShiina's FoldCase after CP932 decoding, so ASCII and full-width Latin
// letters fold the way the engine does. Save names use the Host's save-folder
// API and keep the engine's rule that a bare file name is written to the save
// folder while game files stay read-only.
//
// Register only installs an opcode when Machine.HasHandler reports it missing,
// so the built-in core/system/graphics handlers always win. The package has no
// cgo and no UI dependency.
package fileops
