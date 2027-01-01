package io.github.croccoc.app

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.os.Build
import android.text.format.Formatter

/** Notifications about events that happen while the app is not on screen. */
object Alerts {
    const val SERVICE = 1
    const val OFFER = 2
    private const val RESULT = 3
    const val TEXT = 4
    const val FIND = 5

    const val CHANNEL_TRANSFERS = "transfers"
    private const val CHANNEL_OFFERS = "requests"
    private const val CHANNEL_RESULTS = "results"

    fun createChannels(context: Context) {
        val manager = context.getSystemService(NotificationManager::class.java)
        // Its importance was too low to show the buttons, and the system does not let an app raise it.
        manager.deleteNotificationChannel("offers")
        manager.createNotificationChannels(
            listOf(
                NotificationChannel(CHANNEL_TRANSFERS, context.getString(R.string.notification_channel), NotificationManager.IMPORTANCE_LOW),
                NotificationChannel(CHANNEL_OFFERS, context.getString(R.string.notif_incoming), NotificationManager.IMPORTANCE_HIGH),
                NotificationChannel(CHANNEL_RESULTS, context.getString(R.string.notif_completed), NotificationManager.IMPORTANCE_DEFAULT),
            ),
        )
    }

    fun openApp(context: Context): PendingIntent =
        PendingIntent.getActivity(context, 0, Intent(context, MainActivity::class.java), PendingIntent.FLAG_IMMUTABLE)

    fun action(context: Context, label: Int, action: String, extra: String? = null, value: Long = 0): Notification.Action {
        val intent = Intent(context, TransferService::class.java).setAction(action)
        if (extra != null) intent.putExtra(extra, value)
        val pending = PendingIntent.getForegroundService(
            context, 0, intent, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        val builder = Notification.Action.Builder(null, context.getString(label), pending)
        // Accepting a file or reading a text needs an unlocked phone.
        if (Build.VERSION.SDK_INT >= 31 && (action == TransferService.ACTION_ACCEPT || action == TransferService.ACTION_COPY)) {
            builder.setAuthenticationRequired(true)
        }
        return builder.build()
    }

    fun cancel(context: Context, id: Int) = context.getSystemService(NotificationManager::class.java).cancel(id)

    private fun show(context: Context, id: Int, channel: String, title: String, text: String, vararg actions: Notification.Action) {
        createChannels(context)
        val builder = Notification.Builder(context, channel)
            .setSmallIcon(android.R.drawable.stat_sys_download_done)
            .setContentTitle(title)
            .setContentText(text)
            .setContentIntent(openApp(context))
            .setAutoCancel(true)
        actions.forEach { builder.addAction(it) }
        context.getSystemService(NotificationManager::class.java).notify(id, builder.build())
    }

    fun phase(context: Context, session: Session) {
        val runtime = RuntimeStore(context)
        if (session.phase != Phase.OFFER) cancel(context, OFFER)
        if (runtime.quietNow) return
        val name = session.peerName.ifEmpty { context.getString(R.string.app_name) }
        when (session.phase) {
            Phase.OFFER -> if (runtime.notifyIncoming && !RingManager.foreground) {
                val files = session.offer.filterNot { it.directory }
                val summary = context.getString(R.string.offer_summary, files.size, Formatter.formatShortFileSize(context, session.total))
                // With an app lock the decision is made in the app, after the PIN.
                val actions = if (runtime.hasPinLock) emptyArray() else arrayOf(
                    action(context, R.string.reject, TransferService.ACTION_REJECT, TransferService.EXTRA_SESSION, session.startedAtMs),
                    action(context, R.string.accept, TransferService.ACTION_ACCEPT, TransferService.EXTRA_SESSION, session.startedAtMs),
                )
                show(context, OFFER, CHANNEL_OFFERS, context.getString(R.string.offer_from, name), summary, *actions)
            }
            Phase.DONE -> if (runtime.notifyCompleted) {
                val text = if (session.savedTo.isEmpty()) context.getString(R.string.phase_done) else context.getString(R.string.saved_to, session.savedTo)
                show(context, RESULT, CHANNEL_RESULTS, name, text)
            }
            Phase.FAILED -> if (runtime.notifyFailed) show(context, RESULT, CHANNEL_RESULTS, name, context.getString(R.string.phase_failed))
            Phase.CANCELLED -> if (runtime.notifyCancelled) show(context, RESULT, CHANNEL_RESULTS, name, context.getString(R.string.phase_cancelled))
            else -> Unit
        }
    }

    fun text(context: Context, item: InboxItem) {
        val runtime = RuntimeStore(context)
        if (runtime.quietNow || !runtime.notifyIncoming) return
        val title = context.getString(R.string.text_from, item.peerName)
        if (runtime.hasPinLock) {
            show(context, TEXT, CHANNEL_OFFERS, title, context.getString(R.string.open_to_read))
        } else {
            show(
                context, TEXT, CHANNEL_OFFERS, title, item.body.take(200),
                action(context, R.string.copy_short, TransferService.ACTION_COPY, TransferService.EXTRA_TEXT, item.id),
            )
        }
    }

    fun finding(context: Context, name: String) = show(
        context, FIND, CHANNEL_OFFERS, context.getString(R.string.finding_title), context.getString(R.string.finding_from, name),
        action(context, R.string.stop_sound, TransferService.ACTION_STOP_FINDING),
    )
}
