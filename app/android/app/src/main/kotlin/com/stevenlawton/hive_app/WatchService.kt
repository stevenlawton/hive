package com.stevenlawton.hive_app

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.content.pm.ServiceInfo
import android.os.Build
import android.os.IBinder
import android.os.PowerManager
import org.json.JSONObject
import java.net.HttpURLConnection
import java.net.URL
import java.text.DateFormat
import java.util.Date
import java.util.concurrent.Executors
import java.util.concurrent.ScheduledExecutorService
import java.util.concurrent.TimeUnit

class WatchService : Service() {
    private var poller: ScheduledExecutorService? = null
    private var wakeLock: PowerManager.WakeLock? = null
    private val alerted = mutableMapOf<String, String>()
    private var failures = 0
    private var lastSeen = 0L
    private var homeNetwork: Network? = null

    private val connectivity by lazy { getSystemService(Context.CONNECTIVITY_SERVICE) as ConnectivityManager }

    private val notifications by lazy { getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager }

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onCreate() {
        super.onCreate()
        if (Build.VERSION.SDK_INT >= 26) {
            notifications.createNotificationChannel(
                NotificationChannel(WATCHING, "Watching hive", NotificationManager.IMPORTANCE_LOW)
            )
            notifications.createNotificationChannel(
                NotificationChannel(NEEDS_YOU, "Needs you", NotificationManager.IMPORTANCE_HIGH)
            )
        }
        val status = status("Watching hive")
        if (Build.VERSION.SDK_INT >= 34) {
            startForeground(STATUS_ID, status, ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE)
        } else {
            startForeground(STATUS_ID, status)
        }
        val power = getSystemService(Context.POWER_SERVICE) as PowerManager
        wakeLock = power.newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "hive:watch").apply { acquire() }
        poller = Executors.newSingleThreadScheduledExecutor().also {
            it.scheduleWithFixedDelay(::poll, 0, POLL_SECONDS, TimeUnit.SECONDS)
        }
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int = START_STICKY

    override fun onDestroy() {
        poller?.shutdownNow()
        wakeLock?.release()
        alerted.keys.forEach { notifications.cancel(it, ALERT_ID) }
        notifications.cancel(HOST_DOWN, ALERT_ID)
        super.onDestroy()
    }

    private fun poll() {
        try {
            val address = getSharedPreferences(MainActivity.PREFS, Context.MODE_PRIVATE)
                .getString(MainActivity.ADDRESS, null) ?: return
            val network = connectivity.activeNetwork
            if (!onWifi(network)) return away()
            val connection = URL("$address/api/needs").openConnection() as HttpURLConnection
            connection.connectTimeout = 8000
            connection.readTimeout = 8000
            val body = try {
                check(connection.responseCode == 200) { "status ${connection.responseCode}" }
                connection.inputStream.bufferedReader().readText()
            } finally {
                connection.disconnect()
            }
            apply(JSONObject(body))
            failures = 0
            notifications.cancel(HOST_DOWN, ALERT_ID)
            lastSeen = System.currentTimeMillis()
            homeNetwork = network
            notifications.notify(STATUS_ID, status("Watching hive"))
        } catch (e: Exception) {
            if (homeNetwork != null && connectivity.activeNetwork != homeNetwork) return away()
            if (++failures < FAILURES_BEFORE_WARNING) return
            val since = if (lastSeen == 0L) "" else
                " since " + DateFormat.getTimeInstance(DateFormat.SHORT).format(Date(lastSeen))
            notifications.notify(STATUS_ID, status("Can't reach hive$since. You will not be alerted."))
            if (failures == FAILURES_BEFORE_WARNING && lastSeen != 0L) alertDown(since)
        }
    }

    private fun onWifi(network: Network?): Boolean =
        connectivity.getNetworkCapabilities(network)?.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) == true

    private fun away() {
        failures = 0
        notifications.notify(STATUS_ID, status("Not on home WiFi. Pings come by Telegram."))
    }

    private fun alertDown(since: String) {
        val address = getSharedPreferences(MainActivity.PREFS, Context.MODE_PRIVATE)
            .getString(MainActivity.ADDRESS, null) ?: return
        notifications.notify(
            HOST_DOWN, ALERT_ID,
            builder(NEEDS_YOU)
                .setContentTitle(URL(address).host + " is down")
                .setContentText("No answer from hive$since")
                .setContentIntent(open(null))
                .setAutoCancel(true)
                .build()
        )
    }

    private fun apply(response: JSONObject) {
        val needs = response.getJSONArray("needs")
        val current = mutableSetOf<String>()
        for (i in 0 until needs.length()) {
            val need = needs.getJSONObject(i)
            val session = need.getString("session")
            val waitingFor = need.getString("waitingFor").ifEmpty { "Waiting for you" }
            current.add(session)
            if (alerted[session] == waitingFor) continue
            alerted[session] = waitingFor
            val title = need.getString("tab") + " · " + need.getString("label") + " needs you"
            notifications.notify(
                session, ALERT_ID,
                builder(NEEDS_YOU)
                    .setContentTitle(title)
                    .setContentText(waitingFor)
                    .setContentIntent(open(session))
                    .setAutoCancel(true)
                    .build()
            )
        }
        (alerted.keys - current).toList().forEach {
            alerted.remove(it)
            notifications.cancel(it, ALERT_ID)
        }
    }

    private fun status(text: String): Notification =
        builder(WATCHING)
            .setContentTitle(text)
            .setContentIntent(open(null))
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .build()

    @Suppress("DEPRECATION")
    private fun builder(channel: String): Notification.Builder {
        val builder = if (Build.VERSION.SDK_INT >= 26) Notification.Builder(this, channel) else
            Notification.Builder(this).setPriority(
                if (channel == NEEDS_YOU) Notification.PRIORITY_HIGH else Notification.PRIORITY_LOW
            ).setDefaults(if (channel == NEEDS_YOU) Notification.DEFAULT_ALL else 0)
        return builder.setSmallIcon(R.drawable.ic_hive)
    }

    private fun open(session: String?): PendingIntent {
        val intent = Intent(this, MainActivity::class.java)
            .addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_NEW_TASK)
        if (session != null) intent.putExtra(MainActivity.EXTRA_SESSION, session)
        return PendingIntent.getActivity(
            this, session?.hashCode() ?: 0, intent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        )
    }

    companion object {
        private const val WATCHING = "watching"
        private const val NEEDS_YOU = "needs_you"
        private const val STATUS_ID = 1
        private const val ALERT_ID = 2
        private const val HOST_DOWN = "host-down"
        private const val POLL_SECONDS = 20L
        private const val FAILURES_BEFORE_WARNING = 3
    }
}
