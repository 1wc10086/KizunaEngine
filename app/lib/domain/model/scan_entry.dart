/// A normalized library entry returned by the native scanner.
typedef ScanEntry = ({
  String brandId,
  String brandName,
  String name,
  String directory,
  String dataDirectory,
  String coverPath,
  List<String> extraDirs,
  String scriptPath,
  bool hasScript
});
