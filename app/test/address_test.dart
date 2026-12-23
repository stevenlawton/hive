import 'package:flutter_test/flutter_test.dart';
import 'package:hive_app/address.dart';

void main() {
  test('fills in the scheme and hive port', () {
    expect(normaliseAddress(' 10.0.0.5 '), 'http://10.0.0.5:8787');
    expect(normaliseAddress('box:9000/tabs.html'), 'http://box:9000');
    expect(normaliseAddress('https://hive.example:443'), 'https://hive.example');
  });

  test('rejects what is not an address', () {
    expect(normaliseAddress(''), isNull);
    expect(normaliseAddress('ftp://box'), isNull);
  });
}
