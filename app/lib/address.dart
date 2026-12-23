String? normaliseAddress(String input) {
  var text = input.trim();
  if (text.isEmpty) return null;
  final bare = !text.contains('://');
  if (bare) text = 'http://$text';
  final uri = Uri.tryParse(text);
  if (uri == null || uri.host.isEmpty || !uri.scheme.startsWith('http')) {
    return null;
  }
  final typedPort = RegExp(r':\d+(/|$)').hasMatch(text);
  return Uri(
    scheme: uri.scheme,
    host: uri.host,
    port: bare && !typedPort ? 8787 : (uri.hasPort ? uri.port : null),
  ).toString();
}
