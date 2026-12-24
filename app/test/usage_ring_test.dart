import 'package:flutter_test/flutter_test.dart';
import 'package:hive_app/usage_ring.dart';

void main() {
  test('takes the five hour window', () {
    expect(
        fiveHourPercent(
            '{"windows":[{"kind":"seven_day","percent":7},{"kind":"five_hour","percent":69}]}'),
        69);
  });

  test('shows nothing without one', () {
    expect(fiveHourPercent('{"windows":[]}'), null);
    expect(fiveHourPercent('{"windows":null}'), null);
  });
}
