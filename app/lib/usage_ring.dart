import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';

double? fiveHourPercent(String body) {
  for (final window in (jsonDecode(body)['windows'] as List? ?? const [])) {
    if (window['kind'] == 'five_hour') {
      return (window['percent'] as num).toDouble();
    }
  }
  return null;
}

class UsageRing extends StatefulWidget {
  const UsageRing({super.key, required this.address, required this.onPressed});

  final String address;
  final VoidCallback onPressed;

  @override
  State<UsageRing> createState() => _UsageRingState();
}

class _UsageRingState extends State<UsageRing> {
  double? percent;
  late final Timer timer;
  late final AppLifecycleListener lifecycle;

  @override
  void initState() {
    super.initState();
    timer = Timer.periodic(const Duration(seconds: 15), (_) {
      final state = WidgetsBinding.instance.lifecycleState;
      if (state == null || state == AppLifecycleState.resumed) load();
    });
    lifecycle = AppLifecycleListener(onResume: load);
    load();
  }

  @override
  void didUpdateWidget(UsageRing old) {
    super.didUpdateWidget(old);
    if (old.address != widget.address) load();
  }

  @override
  void dispose() {
    timer.cancel();
    lifecycle.dispose();
    super.dispose();
  }

  Future<void> load() async {
    final client = HttpClient()..connectionTimeout = const Duration(seconds: 8);
    try {
      final request =
          await client.getUrl(Uri.parse('${widget.address}/api/usage'));
      final response = await request.close().timeout(const Duration(seconds: 8));
      final body = await response.transform(utf8.decoder).join();
      final latest = response.statusCode == 200 ? fiveHourPercent(body) : null;
      if (mounted) setState(() => percent = latest);
    } catch (_) {
      if (mounted) setState(() => percent = null);
    } finally {
      client.close(force: true);
    }
  }

  @override
  Widget build(BuildContext context) {
    final used = percent;
    if (used == null) return const SizedBox.shrink();
    final ink = Theme.of(context).appBarTheme.foregroundColor!;
    return IconButton(
      tooltip: 'Usage',
      onPressed: widget.onPressed,
      icon: SizedBox.square(
        dimension: 30,
        child: Stack(alignment: Alignment.center, children: [
          SizedBox.expand(
            child: CircularProgressIndicator(
              value: used / 100,
              strokeWidth: 3.5,
              color: used >= 80 ? Theme.of(context).colorScheme.error : ink,
              backgroundColor: ink.withValues(alpha: 0.2),
            ),
          ),
          Text('${used.round()}',
              textScaler: TextScaler.noScaling,
              style: TextStyle(
                  color: ink, fontSize: 11, fontWeight: FontWeight.bold)),
        ]),
      ),
    );
  }
}
