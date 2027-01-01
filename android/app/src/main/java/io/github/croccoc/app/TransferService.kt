package io.github.croccoc.app

import android.app.Notification
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.os.PowerManager

/** Keeps a running transfer alive in the background, and the ring in ready mode. */
class TransferService : Service() {
    private val handler = Handler(Looper.getMainLooper())
    private var wakeLock: PowerManager.WakeLock? = null
    private var lastPhase = Phase.IDLE
    private var types = 0
    private var lastStart = 0

    private val tick = object : Runnable {
        override fun run() {
            val session = Transfers.session
            if (session.phase != lastPhase) {
                if (session.running || lastPhase != Phase.IDLE) Alerts.phase(this@TransferService, session)
                lastPhase = session.phase
            }
            val ready = RuntimeStore(applicationContext).backgroundReady
            if (!session.running && !ready) {
                // A transfer that starts now needs a new service.
                instance = null
                types = 0
                stopForeground(STOP_FOREGROUND_REMOVE)
                // A start that arrived in between keeps this service.
                stopSelf(lastStart)
                return
            }
            hold(session.running)
            show(session.running, ready)
            handler.removeCallbacks(this)
            // Ready mode waits for wake() and costs nothing in between.
            if (session.running) handler.postDelayed(this, 1000)
        }
    }

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onCreate() {
        super.onCreate()
        instance = this
        Alerts.createChannels(this)
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        instance = this
        lastStart = startId
        show(Transfers.session.running, RuntimeStore(this).backgroundReady)
        when (intent?.action) {
            ACTION_ACCEPT, ACTION_REJECT -> {
                // The offer can change between the notification and the tap.
                if (intent.getLongExtra(EXTRA_SESSION, 0) == Transfers.session.startedAtMs) {
                    Transfers.decide(this, intent.action == ACTION_ACCEPT)
                }
                Alerts.cancel(this, Alerts.OFFER)
            }
            ACTION_COPY -> {
                RingManager.inbox.firstOrNull { it.id == intent.getLongExtra(EXTRA_TEXT, 0) }
                    ?.let { RingManager.copyText(this, it.body) }
                Alerts.cancel(this, Alerts.TEXT)
            }
            ACTION_STOP_FINDING -> {
                RingManager.stopFinding()
                Alerts.cancel(this, Alerts.FIND)
            }
            ACTION_STOP_READY -> RuntimeStore(this).backgroundReady = false
        }
        RingManager.refresh(this)
        handler.post(tick)
        // Ready mode comes back after the system closes the process; a transfer cannot.
        return if (RuntimeStore(this).backgroundReady) START_STICKY else START_NOT_STICKY
    }

    // Android 15 limits the data sync type; stop cleanly instead of being killed.
    override fun onTimeout(startId: Int, fgsType: Int) {
        instance = null
        Transfers.cancel(applicationContext)
        stopSelf()
    }

    override fun onDestroy() {
        if (instance === this) instance = null
        handler.removeCallbacksAndMessages(null)
        hold(false)
    }

    private fun hold(on: Boolean) {
        if (on && wakeLock == null) {
            wakeLock = getSystemService(PowerManager::class.java)
                .newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "croccoc:transfer")
                .apply { acquire(6 * 60 * 60 * 1000L) }
        } else if (!on) {
            wakeLock?.takeIf { it.isHeld }?.release()
            wakeLock = null
        }
    }

    private fun show(transfer: Boolean, ready: Boolean) {
        val wanted = if (ready) ServiceInfo.FOREGROUND_SERVICE_TYPE_CONNECTED_DEVICE else ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC
        val notification = notification(transfer)
        if (wanted != types) {
            startForeground(Alerts.SERVICE, notification, wanted)
            types = wanted
        } else {
            getSystemService(NotificationManager::class.java).notify(Alerts.SERVICE, notification)
        }
    }

    private fun notification(transfer: Boolean): Notification {
        val session = Transfers.session
        val builder = Notification.Builder(this, Alerts.CHANNEL_TRANSFERS)
            .setSmallIcon(if (session.sending) android.R.drawable.stat_sys_upload else android.R.drawable.stat_sys_download)
            .setContentTitle(session.peerName.takeIf { transfer && it.isNotEmpty() } ?: getString(R.string.app_name))
            .setContentText(getString(if (transfer) phaseLabel(session.phase) else R.string.ready_notification))
            .setContentIntent(Alerts.openApp(this))
            .setOnlyAlertOnce(true)
            .setOngoing(true)
        if (!transfer) {
            builder.setSmallIcon(android.R.drawable.stat_sys_download_done)
            builder.addAction(Alerts.action(this, R.string.turn_off, ACTION_STOP_READY))
        }
        if (session.phase == Phase.TRANSFERRING && session.total > 0) {
            builder.setProgress(1000, (session.done * 1000 / session.total).toInt().coerceIn(0, 1000), false)
        }
        return builder.build()
    }

    companion object {
        const val ACTION_ACCEPT = "io.github.croccoc.app.ACCEPT"
        const val ACTION_REJECT = "io.github.croccoc.app.REJECT"
        const val ACTION_COPY = "io.github.croccoc.app.COPY"
        const val ACTION_STOP_FINDING = "io.github.croccoc.app.STOP_FINDING"
        const val ACTION_STOP_READY = "io.github.croccoc.app.STOP_READY"
        const val EXTRA_SESSION = "session"
        const val EXTRA_TEXT = "text"

        @Volatile
        private var instance: TransferService? = null

        /**
         * Shows the current state in the service, and starts it when needed. In ready mode
         * it runs already, because Android refuses a new foreground service from the background.
         */
        fun wake(context: Context) {
            instance?.let { service ->
                service.handler.post(service.tick)
                return
            }
            try {
                context.startForegroundService(Intent(context, TransferService::class.java))
            } catch (error: IllegalStateException) {
                // The transfer still runs for as long as the system keeps the process.
            }
        }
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
