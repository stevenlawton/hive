import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:webview_flutter/webview_flutter.dart';

import 'address.dart';
import 'bar.dart';
import 'bee.dart';
import 'usage_ring.dart';

const hive = MethodChannel('hive');
const builtInAddress = String.fromEnvironment('HIVE_ADDRESS');

void main() => runApp(const HiveApp());

class HiveApp extends StatelessWidget {
  const HiveApp({super.key});

  @override
  Widget build(BuildContext context) {
    ThemeData theme(Brightness brightness) {
      final dark = brightness == Brightness.dark;
      final ground = Color(dark ? 0xFF161006 : 0xFFFCF3D6);
      final ink = Color(dark ? 0xFFF8ECCE : 0xFF2A1C06);
      final honey = Color(dark ? 0xFF7A5208 : 0xFFEEAB1C);
      return ThemeData(
        colorScheme: ColorScheme.fromSeed(
          seedColor: const Color(0xFFEEAB1C),
          brightness: brightness,
          surface: ground,
          onSurface: ink,
          primary: Color(dark ? 0xFFF2BD3C : 0xFF7A4D0E),
        ),
        appBarTheme: AppBarTheme(
          backgroundColor: honey,
          foregroundColor: ink,
          scrolledUnderElevation: 0,
        ),
      );
    }

    return MaterialApp(
      title: 'Hive',
      theme: theme(Brightness.light),
      darkTheme: theme(Brightness.dark),
      home: const Home(),
    );
  }
}

class Home extends StatefulWidget {
  const Home({super.key});

  @override
  State<Home> createState() => _HomeState();
}

class _HomeState extends State<Home> {
  String? address;
  bool watch = true;
  bool loaded = false;
  bool flying = false;
  String? problem;
  String? queued;
  Counts counts = (waiting: 0, asleep: 0);
  late final WebViewController web;

  @override
  void initState() {
    super.initState();
    web = WebViewController()
      ..setJavaScriptMode(JavaScriptMode.unrestricted)
      ..setBackgroundColor(Colors.transparent)
      ..addJavaScriptChannel('HiveApp', onMessageReceived: (message) {
        final latest = officeCounts(message.message);
        if (latest != null && latest != counts) {
          setState(() => counts = latest);
        }
      })
      ..setNavigationDelegate(NavigationDelegate(
        onNavigationRequest: (request) =>
            Uri.parse(request.url).host == Uri.parse(address!).host
                ? NavigationDecision.navigate
                : NavigationDecision.prevent,
        onPageStarted: (_) => setState(() {
          problem = null;
          flying = true;
        }),
        onPageFinished: (_) {
          setState(() => flying = false);
          web.runJavaScript(
              "document.documentElement.classList.add('in-app')");
          final action = queued;
          queued = null;
          if (action != null) inOffice(action);
        },
        onWebResourceError: (error) {
          if (error.isForMainFrame ?? false) {
            setState(() {
              problem = error.description;
              flying = false;
            });
          }
        },
      ));
    hive.setMethodCallHandler((call) async {
      if (call.method == 'open') show(call.arguments as String);
    });
    start();
  }

  Future<void> start() async {
    final settings = await hive.invokeMapMethod<String, Object?>('settings');
    final session = await hive.invokeMethod<String>('takeSession');
    address = settings?['address'] as String?;
    watch = settings?['watch'] as bool? ?? true;
    setState(() => loaded = true);
    if (address == null) return;
    show(session);
    await hive.invokeMethod('resume');
  }

  void show(String? session) {
    final page = Uri.parse('$address/tabs.html');
    web.loadRequest(
        session == null ? page : page.replace(fragment: session));
  }

  Future<void> inOffice(String action) async {
    final url = await web.currentUrl();
    if (url == null || Uri.parse(url).path != '/tabs.html') {
      queued = action;
      show(null);
      return;
    }
    await web.runJavaScript(
        '(function go(){if(!opened)return setTimeout(go,200);$action})()');
  }

  void more(More choice) {
    switch (choice) {
      case More.sleeping:
        inOffice("document.getElementById('old').click()");
      case More.backlog:
        web.loadRequest(Uri.parse('$address/'));
      case More.settings:
        openSettings();
    }
  }

  Future<void> openSettings() async {
    final saved = await Navigator.of(context).push<(String, bool)>(
      MaterialPageRoute(builder: (_) => Setup(address: address, watch: watch)),
    );
    if (saved != null) await save(saved);
  }

  Future<void> save((String, bool) settings) async {
    setState(() {
      address = settings.$1;
      watch = settings.$2;
      problem = null;
    });
    await hive.invokeMethod('save', {'address': address, 'watch': watch});
    show(null);
  }

  @override
  Widget build(BuildContext context) {
    if (!loaded) return const Scaffold();
    if (address == null) {
      return Setup(address: null, watch: watch, onSaved: save);
    }
    return PopScope(
      canPop: false,
      onPopInvokedWithResult: (didPop, _) async {
        if (didPop) return;
        if (await web.canGoBack()) {
          await web.goBack();
        } else {
          await SystemNavigator.pop();
        }
      },
      child: Scaffold(
        appBar: AppBar(
          title: const Text('Hive'),
          toolbarHeight: 44,
          actions: barActions(
            counts: counts,
            usage: UsageRing(
                address: address!,
                onPressed: () =>
                    inOffice("document.getElementById('usage').click()")),
            onWaiting: () => inOffice(
                "show(null);document.getElementById('needsCount').scrollIntoView()"),
            onMessages: () =>
                inOffice("document.getElementById('feed').click()"),
            onReload: () => show(null),
            onMore: more,
          ),
        ),
        body: problem == null
            ? Stack(children: [
                WebViewWidget(controller: web),
                if (flying)
                  const IgnorePointer(child: Center(child: Bee(size: 96))),
              ])
            : Center(
                child: Padding(
                  padding: const EdgeInsets.all(24),
                  child: Column(mainAxisSize: MainAxisSize.min, children: [
                    const Bee(size: 120, mood: BeeMood.lost),
                    const SizedBox(height: 16),
                    Text("Can't reach hive at $address",
                        textAlign: TextAlign.center),
                    const SizedBox(height: 8),
                    Text(problem!, textAlign: TextAlign.center),
                    const SizedBox(height: 16),
                    FilledButton(
                        onPressed: () => show(null),
                        child: const Text('Try again')),
                  ]),
                ),
              ),
      ),
    );
  }
}

class Setup extends StatefulWidget {
  const Setup(
      {super.key, required this.address, required this.watch, this.onSaved});

  final String? address;
  final bool watch;
  final void Function((String, bool))? onSaved;

  @override
  State<Setup> createState() => _SetupState();
}

class _SetupState extends State<Setup> {
  late final field = TextEditingController(text: widget.address ?? builtInAddress);
  late bool watch = widget.watch;
  bool checking = false;
  String? problem;

  Future<void> connect() async {
    final address = normaliseAddress(field.text);
    if (address == null) {
      setState(() => problem = 'That is not an address.');
      return;
    }
    setState(() {
      checking = true;
      problem = null;
    });
    final failure = await check(address);
    if (!mounted) return;
    setState(() {
      checking = false;
      problem = failure;
    });
    if (failure != null) return;
    if (widget.onSaved != null) {
      widget.onSaved!((address, watch));
    } else {
      Navigator.of(context).pop((address, watch));
    }
  }

  Future<String?> check(String address) async {
    final client = HttpClient()..connectionTimeout = const Duration(seconds: 8);
    try {
      final request = await client.getUrl(Uri.parse('$address/api/needs'));
      final response = await request.close().timeout(const Duration(seconds: 8));
      final body = await response.transform(utf8.decoder).join();
      if (response.statusCode == 404) {
        return 'That hive is too old for this app. Restart hive and try again.';
      }
      if (response.statusCode != 200) {
        return 'Hive answered ${response.statusCode}: $body';
      }
      return null;
    } catch (e) {
      return "Can't reach $address. Is this phone on the same network?";
    } finally {
      client.close(force: true);
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: const Text('Connect to hive')),
      body: ListView(padding: const EdgeInsets.all(20), children: [
        TextField(
          controller: field,
          keyboardType: TextInputType.url,
          autocorrect: false,
          decoration: const InputDecoration(
              labelText: 'Hive address',
              hintText: '192.168.0.10:8787',
              border: OutlineInputBorder()),
          onSubmitted: (_) => connect(),
        ),
        const SizedBox(height: 8),
        SwitchListTile(
          contentPadding: EdgeInsets.zero,
          title: const Text('Tell me when a Claude needs me'),
          subtitle: const Text(
              'Keeps watching with the app closed. Uses some battery.'),
          value: watch,
          onChanged: (value) => setState(() => watch = value),
        ),
        if (problem != null)
          Text(problem!,
              style: TextStyle(color: Theme.of(context).colorScheme.error)),
        const SizedBox(height: 12),
        if (checking)
          const Center(child: Bee(size: 72, mood: BeeMood.busy)),
        FilledButton(
            onPressed: checking ? null : connect,
            child: Text(checking ? 'Checking…' : 'Connect')),
      ]),
    );
  }
}
