import 'package:flutter_test/flutter_test.dart';
import 'package:hive_app/bar.dart';

void main() {
  test('reads the counts the office sends', () {
    expect(officeCounts('{"waiting":3,"asleep":2}'), (waiting: 3, asleep: 2));
    expect(officeCounts('nonsense'), null);
    expect(officeCounts('{}'), null);
  });
}
