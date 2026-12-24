import 'dart:convert';

import 'package:flutter/material.dart';

typedef Counts = ({int waiting, int asleep});

Counts? officeCounts(String message) {
  try {
    final data = jsonDecode(message);
    return (waiting: data['waiting'] as int, asleep: data['asleep'] as int);
  } catch (_) {
    return null;
  }
}

enum More { sleeping, backlog, settings }

List<Widget> barActions({
  required Counts counts,
  required Widget usage,
  required VoidCallback onWaiting,
  required VoidCallback onMessages,
  required VoidCallback onReload,
  required void Function(More) onMore,
}) => [
  IconButton(
    tooltip: 'Waiting on you',
    onPressed: onWaiting,
    icon: Badge.count(
      count: counts.waiting,
      isLabelVisible: counts.waiting > 0,
      child: const Icon(Icons.front_hand_outlined),
    ),
  ),
  IconButton(
    tooltip: 'Messages',
    onPressed: onMessages,
    icon: const Icon(Icons.forum_outlined),
  ),
  usage,
  IconButton(
    tooltip: 'Reload',
    onPressed: onReload,
    icon: const Icon(Icons.refresh),
  ),
  PopupMenuButton<More>(
    onSelected: onMore,
    itemBuilder: (_) => [
      PopupMenuItem(
        value: More.sleeping,
        child: Text(
          counts.asleep > 0 ? 'Sleeping (${counts.asleep})' : 'Sleeping',
        ),
      ),
      const PopupMenuItem(value: More.backlog, child: Text('Backlog')),
      const PopupMenuItem(value: More.settings, child: Text('Settings')),
    ],
  ),
];
