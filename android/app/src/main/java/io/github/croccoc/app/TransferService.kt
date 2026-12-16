package io.github.croccoc.app

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.os.PowerManager

/** Keeps a running transfer alive while the app is in the background. */
class TransferService : Service() {
    private val handler = Handler(Looper.getMainLooper())
    private var wakeLock: PowerManager.WakeLock? = null

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        val manager = getSystemService(NotificationManager::class.java)
        manager.createNotificationChannel(
            NotificationChannel(CHANNEL, getString(R.string.notification_channel), NotificationManager.IMPORTANCE_LOW),
        )
        startForeground(1, notification(), ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC)
        if (wakeLock == null) {
            wakeLock = getSystemService(PowerManager::class.java)
                .newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "croccoc:transfer")
                .apply { acquire(6 * 60 * 60 * 1000L) }
        }
        handler.removeCallbacksAndMessages(null)
        handler.post(object : Runnable {
            override fun run() {
                if (Transfers.session.running) {
                    manager.notify(1, notification())
                    handler.postDelayed(this, 1000)
                } else {
                    stopForeground(STOP_FOREGROUND_REMOVE)
                    stopSelf()
                }
            }
        })
        // A restarted process has no engine to supervise.
        return START_NOT_STICKY
    }

    // Android 15 limits this service type; stop cleanly instead of being killed.
    override fun onTimeout(startId: Int, fgsType: Int) {
        Transfers.cancel(applicationContext)
        stopSelf()
    }

    override fun onDestroy() {
        handler.removeCallbacksAndMessages(null)
        wakeLock?.takeIf { it.isHeld }?.release()
        wakeLock = null
    }

    private fun notification(): Notification {
        val session = Transfers.session
        val open = PendingIntent.getActivity(
            this, 0, Intent(this, MainActivity::class.java), PendingIntent.FLAG_IMMUTABLE,
        )
        val builder = Notification.Builder(this, CHANNEL)
            .setSmallIcon(android.R.drawable.stat_sys_upload)
            .setContentTitle(getString(R.string.app_name))
            .setContentText(getString(phaseLabel(session.phase)))
            .setContentIntent(open)
            .setOnlyAlertOnce(true)
            .setOngoing(true)
        if (session.phase == Phase.TRANSFERRING && session.total > 0) {
            builder.setProgress(1000, (session.done * 1000 / session.total).toInt().coerceIn(0, 1000), false)
        }
        return builder.build()
    }

    private companion object {
        const val CHANNEL = "transfers"
    }
}

fun phaseLabel(phase: Phase): Int = when (phase) {
    Phase.IDLE, Phase.PREPARING -> R.string.phase_preparing
    Phase.WAITING -> R.string.phase_waiting
    Phase.OFFER -> R.string.phase_offer
    Phase.TRANSFERRING -> R.string.phase_transferring
    Phase.FINISHING -> R.string.phase_finishing
    Phase.DONE -> R.string.phase_done
    Phase.FAILED -> R.string.phase_failed
    Phase.CANCELLED -> R.string.phase_cancelled
}
