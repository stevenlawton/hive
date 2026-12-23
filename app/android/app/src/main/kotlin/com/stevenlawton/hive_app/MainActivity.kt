package com.stevenlawton.hive_app

import android.Manifest
import android.annotation.SuppressLint
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.PowerManager
import android.provider.Settings
import io.flutter.embedding.android.FlutterActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.MethodChannel

class MainActivity : FlutterActivity() {
    private var channel: MethodChannel? = null
    private var session: String? = null

    override fun onCreate(savedInstanceState: Bundle?) {
        session = intent?.getStringExtra(EXTRA_SESSION)
        super.onCreate(savedInstanceState)
    }

    override fun configureFlutterEngine(flutterEngine: FlutterEngine) {
        super.configureFlutterEngine(flutterEngine)
        val prefs = getSharedPreferences(PREFS, Context.MODE_PRIVATE)
        channel = MethodChannel(flutterEngine.dartExecutor.binaryMessenger, "hive")
        channel?.setMethodCallHandler { call, result ->
            when (call.method) {
                "settings" -> result.success(
                    mapOf("address" to prefs.getString(ADDRESS, null), "watch" to prefs.getBoolean(WATCH, true))
                )
                "save" -> {
                    prefs.edit()
                        .putString(ADDRESS, call.argument<String>("address"))
                        .putBoolean(WATCH, call.argument<Boolean>("watch") ?: true)
                        .apply()
                    applyWatch(prefs.getBoolean(WATCH, true))
                    result.success(null)
                }
                "resume" -> {
                    if (prefs.getString(ADDRESS, null) != null) applyWatch(prefs.getBoolean(WATCH, true))
                    result.success(null)
                }
                "takeSession" -> {
                    result.success(session)
                    session = null
                }
                else -> result.notImplemented()
            }
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        intent.getStringExtra(EXTRA_SESSION)?.let { channel?.invokeMethod("open", it) }
    }

    private fun applyWatch(watch: Boolean) {
        val service = Intent(this, WatchService::class.java)
        if (!watch) {
            stopService(service)
            return
        }
        if (Build.VERSION.SDK_INT >= 33 &&
            checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
        ) {
            requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS), 1)
        } else {
            askToStayAwake()
        }
        if (Build.VERSION.SDK_INT >= 26) startForegroundService(service) else startService(service)
    }

    override fun onRequestPermissionsResult(requestCode: Int, permissions: Array<String>, grantResults: IntArray) {
        super.onRequestPermissionsResult(requestCode, permissions, grantResults)
        askToStayAwake()
    }

    @SuppressLint("BatteryLife")
    private fun askToStayAwake() {
        val power = getSystemService(Context.POWER_SERVICE) as PowerManager
        if (Build.VERSION.SDK_INT < 23 || power.isIgnoringBatteryOptimizations(packageName)) return
        startActivity(
            Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS, Uri.parse("package:$packageName"))
        )
    }

    companion object {
        const val PREFS = "hive"
        const val ADDRESS = "address"
        const val WATCH = "watch"
        const val EXTRA_SESSION = "session"
    }
}
