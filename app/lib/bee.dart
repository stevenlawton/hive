import 'dart:math';

import 'package:flutter/material.dart';

enum BeeMood { flying, busy, lost }

class BeeKind {
  const BeeKind(this.head, this.body, this.stripe, this.eye, [this.tail]);

  final Color head;
  final Color body;
  final Color stripe;
  final Color eye;
  final Color? tail;

  static const all = [
    BeeKind(
      Color(0xFFFFCF33),
      Color(0xFF241A0C),
      Color(0xFFFFCF33),
      Color(0xFF241A0C),
    ),
    BeeKind(
      Color(0xFFFFDF6B),
      Color(0xFF241A0C),
      Color(0xFFFFB000),
      Color(0xFF241A0C),
      Color(0xFFFFFAF0),
    ),
    BeeKind(
      Color(0xFFE8742C),
      Color(0xFF7A2E12),
      Color(0xFFF5A15A),
      Color(0xFF241A0C),
    ),
    BeeKind(
      Color(0xFF4A46A0),
      Color(0xFF1D1A45),
      Color(0xFF6F6AD0),
      Color(0xFFFFFFFF),
    ),
    BeeKind(
      Color(0xFF3FC98A),
      Color(0xFF0F5C46),
      Color(0xFF8FF0BD),
      Color(0xFF062B1F),
    ),
    BeeKind(
      Color(0xFFE9E4D6),
      Color(0xFF1C2633),
      Color(0xFF57C7EE),
      Color(0xFF1C2633),
    ),
    BeeKind(
      Color(0xFFFF9EC4),
      Color(0xFF7C2350),
      Color(0xFFFFD1E4),
      Color(0xFF3A0D24),
    ),
  ];
}

class Bee extends StatefulWidget {
  const Bee({super.key, required this.size, this.mood = BeeMood.flying});

  final double size;
  final BeeMood mood;

  @override
  State<Bee> createState() => _BeeState();
}

class _BeeState extends State<Bee> with SingleTickerProviderStateMixin {
  final kind = BeeKind.all[Random().nextInt(BeeKind.all.length)];
  late final controller = AnimationController(
    vsync: this,
    duration: const Duration(seconds: 3),
  );

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (MediaQuery.disableAnimationsOf(context)) {
      controller.stop();
    } else if (!controller.isAnimating) {
      controller.repeat();
    }
  }

  @override
  void dispose() {
    controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => CustomPaint(
    size: Size(widget.size * 2, widget.size * 1.4),
    painter: BeePainter(
      controller,
      kind,
      widget.mood,
      widget.size,
      Theme.of(context).colorScheme.onSurface,
    ),
  );
}

class BeePainter extends CustomPainter {
  BeePainter(this.time, this.kind, this.mood, this.size, this.ink)
    : super(repaint: time);

  final Animation<double> time;
  final BeeKind kind;
  final BeeMood mood;
  final double size;
  final Color ink;

  static const dark = Color(0xFF241A0C);
  static const wing = Color(0xFFDFF1FF);
  static const edge = Color(0xFF5E93C4);
  static const honey = Color(0xFFEEAB1C);

  Offset path(double t) {
    final a = t * 2 * pi;
    return switch (mood) {
      BeeMood.flying => Offset(sin(a) * size * .5, sin(a * 2) * size * .22),
      BeeMood.busy => Offset(sin(a * 9) * size * .04, sin(a * 6) * size * .08),
      BeeMood.lost => Offset(
        sin(a) * size * .25,
        sin(a * 2).abs() * size * .08,
      ),
    };
  }

  @override
  void paint(Canvas canvas, Size area) {
    final t = time.value;
    final centre = area.center(Offset.zero);
    final here = centre + path(t);
    final u = size / 20;

    if (mood == BeeMood.flying) {
      for (var i = 1; i <= 6; i++) {
        canvas.drawCircle(
          centre + path((t - i * .035) % 1),
          u * (1.1 - i * .12),
          Paint()..color = honey.withValues(alpha: 1 - i * .14),
        );
      }
    }

    final facingLeft = mood != BeeMood.busy && cos(t * 2 * pi) < 0;
    canvas.save();
    canvas.translate(here.dx, here.dy);
    if (mood == BeeMood.lost) canvas.rotate(sin(t * 2 * pi) * .25);
    canvas.scale(facingLeft ? -u : u, u);
    canvas.translate(-10, -8);

    void px(Color colour, double x, double y, double w, double h) =>
        canvas.drawRect(
          Rect.fromLTWH(x, y, w, h),
          Paint()
            ..color = colour
            ..isAntiAlias = false,
        );

    final beats = mood == BeeMood.lost ? 6 : 24;
    final up = (t * beats) % 1 < .5 ? 0.0 : 2.0;
    px(edge, 5, up, 5, 6);
    px(edge, 10, 2 + up, 4, 4);
    px(wing, 6, 1 + up, 3, 5);
    px(wing, 11, 3 + up, 2, 3);
    px(dark, 1, 9, 2, 1);
    px(kind.body, 3, 6, 9, 8);
    px(kind.body, 4, 5, 7, 10);
    px(kind.stripe, 5, 5, 2, 10);
    px(kind.stripe, 9, 6, 2, 8);
    if (kind.tail case final tail?) px(tail, 3, 6, 2, 8);
    px(kind.stripe, 11, 6, 1, 8);
    px(kind.head, 12, 5, 6, 8);
    if (mood == BeeMood.lost) {
      px(kind.eye, 14, 8, 3, 1);
    } else {
      px(kind.eye, 15, 7, 2, 3);
    }
    px(ink, 14, 3, 1, 2);
    px(ink, 17, 3, 1, 2);
    px(ink, 13, 2, 1, 1);
    px(ink, 18, 2, 1, 1);
    canvas.restore();

    if (mood == BeeMood.lost) {
      final mark = TextPainter(
        text: TextSpan(
          text: '?',
          style: TextStyle(
            fontSize: size * .3,
            fontWeight: FontWeight.bold,
            color: ink.withValues(alpha: .4 + .6 * sin(t * pi)),
          ),
        ),
        textDirection: TextDirection.ltr,
      )..layout();
      mark.paint(
        canvas,
        Offset(here.dx + size * .35, here.dy - size * .7 - sin(t * pi) * u),
      );
    }
  }

  @override
  bool shouldRepaint(BeePainter old) =>
      old.kind != kind ||
      old.mood != mood ||
      old.size != size ||
      old.ink != ink;
}
