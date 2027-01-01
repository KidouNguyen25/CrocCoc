package io.github.croccoc.app

import android.content.Context
import android.os.Environment
import android.text.format.Formatter
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.io.File
import java.net.InetSocketAddress
import java.net.Socket

/** Totals and the last 14 days. */
@Composable
fun StatsCard() {
    val context = LocalContext.current
    val palette = LocalCrocPalette.current
    var version by remember { mutableIntStateOf(0) }
    val stats = remember(version, Transfers.session.phase) { StatsStore.get(context).snapshot() }
    val moved = stats.total.sentCount + stats.total.receivedCount
    if (moved + stats.total.failedCount == 0) return
    SectionCard {
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
            SectionTitle(stringResource(R.string.stats_title))
            TextAction(stringResource(R.string.stats_reset), palette.muted) {
                StatsStore.get(context).reset()
                version++
            }
        }
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            Figure(stringResource(R.string.history_sent), Formatter.formatShortFileSize(context, stats.total.sentBytes), Modifier.weight(1f))
            Figure(stringResource(R.string.history_received), Formatter.formatShortFileSize(context, stats.total.receivedBytes), Modifier.weight(1f))
            Figure(stringResource(R.string.stats_best), Formatter.formatShortFileSize(context, stats.bestBytesPerSec) + "/s", Modifier.weight(1f))
        }
        val most = stats.days.maxOf { (_, day) -> day.sentBytes + day.receivedBytes }
        if (most > 0) {
            val spoken = stringResource(R.string.stats_chart, Formatter.formatShortFileSize(context, most))
            Column(Modifier.clearAndSetSemantics { contentDescription = spoken }, verticalArrangement = Arrangement.spacedBy(6.dp)) {
                Row(Modifier.fillMaxWidth().height(64.dp), horizontalArrangement = Arrangement.spacedBy(4.dp), verticalAlignment = Alignment.Bottom) {
                    stats.days.forEach { (_, day) ->
                        Column(Modifier.weight(1f).fillMaxHeight(), verticalArrangement = Arrangement.Bottom) {
                            val sent = day.sentBytes.toFloat() / most
                            val received = day.receivedBytes.toFloat() / most
                            if (received > 0) Box(Modifier.fillMaxWidth().height((62 * received).coerceAtLeast(2f).dp).background(palette.leaf))
                            if (sent > 0) Box(Modifier.fillMaxWidth().height((62 * sent).coerceAtLeast(2f).dp).background(palette.amber))
                            if (sent + received == 0f) Box(Modifier.fillMaxWidth().height(2.dp).background(palette.border))
                        }
                    }
                }
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                    Text(stringResource(R.string.stats_range), fontSize = 12.sp, color = palette.faint)
                    Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                        Legend(palette.amber, stringResource(R.string.history_sent))
                        Legend(palette.leaf, stringResource(R.string.history_received))
                    }
                }
            }
        }
        if (stats.total.failedCount > 0) {
            Text(stringResource(R.string.stats_counts, moved, stats.total.failedCount), fontSize = 12.5.sp, color = palette.faint)
        }
    }
}

@Composable
private fun Figure(label: String, value: String, modifier: Modifier) {
    val palette = LocalCrocPalette.current
    Column(modifier, verticalArrangement = Arrangement.spacedBy(2.dp)) {
        Text(value, fontSize = 18.sp, fontWeight = FontWeight.Bold, color = palette.ink, maxLines = 1)
        Text(label, fontSize = 12.sp, color = palette.faint, maxLines = 1)
    }
}

@Composable
private fun Legend(color: androidx.compose.ui.graphics.Color, label: String) {
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(5.dp)) {
        Box(Modifier.size(8.dp).clip(RoundedCornerShape(2.dp)).background(color))
        Text(label, fontSize = 12.sp, color = LocalCrocPalette.current.faint)
    }
}

/** One result of the connection check. A good result needs no advice. */
data class Check(val label: Int, val detail: String, val advice: Int = 0)

object ConnectionCheck {
    /** Looks at each part that a transfer needs. Call off the main thread. */
    fun run(context: Context): List<Check> {
        val runtime = RuntimeStore(context)
        val checks = mutableListOf<Check>()
        val engine = File(context.applicationInfo.nativeLibraryDir, "libcroccoc.so")
        checks += Check(R.string.check_engine, "", if (engine.canExecute()) 0 else R.string.check_engine_bad)

        val addresses = DiscoveryManager.localInterfaces().map { it.second }
        checks += Check(R.string.check_network, addresses.take(3).joinToString(", "), if (addresses.isEmpty()) R.string.check_network_bad else 0)

        val relay = Settings(context).relayAddress
        val started = System.nanoTime()
        val reached = runCatching {
            Socket().use { it.connect(InetSocketAddress(relay.substringBeforeLast(':').trim('[', ']'), relay.substringAfterLast(':').toInt()), 5_000) }
        }.isSuccess
        val took = (System.nanoTime() - started) / 1_000_000
        checks += Check(R.string.settings_relay, if (reached) "$relay · $took ms" else relay, if (reached) 0 else R.string.check_relay_bad)

        checks += Check(
            R.string.check_ring,
            if (RingManager.listening) "TCP ${Ring.PORT}" else "",
            when {
                RingManager.listening -> 0
                !runtime.autoDiscovery -> R.string.check_ring_off
                else -> R.string.check_ring_bad
            },
        )
        val paired = IdentityStore.get(context).manager.listPeers().count { it.usable }
        checks += Check(R.string.check_devices, "${RingManager.online.size}/$paired", if (RingManager.online.isEmpty()) R.string.check_devices_bad else 0)

        val writable = Environment.getExternalStorageState() == Environment.MEDIA_MOUNTED
        checks += Check(R.string.check_storage, "Downloads/${runtime.receiveSubfolder}", if (writable) 0 else R.string.check_storage_bad)
        return checks
    }
}

@Composable
fun CheckCard() {
    val context = LocalContext.current
    val palette = LocalCrocPalette.current
    val scope = rememberCoroutineScope()
    var running by remember { mutableStateOf(false) }
    var checks by remember { mutableStateOf<List<Check>>(emptyList()) }
    SectionCard {
        SectionTitle(stringResource(R.string.check_title))
        if (checks.isEmpty()) Text(stringResource(R.string.check_hint), fontSize = 12.5.sp, lineHeight = 18.sp, color = palette.faint)
        checks.forEachIndexed { index, check ->
            if (index > 0) HorizontalDivider(color = palette.border)
            Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                Box(Modifier.padding(top = 6.dp).size(8.dp).clip(CircleShape).background(if (check.advice == 0) palette.leaf else palette.amber))
                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    Text(stringResource(check.label), fontSize = 13.5.sp, fontWeight = FontWeight.SemiBold, color = palette.ink)
                    if (check.detail.isNotEmpty()) Text(check.detail, fontFamily = FontFamily.Monospace, fontSize = 12.sp, color = palette.faint)
                    if (check.advice != 0) Text(stringResource(check.advice), fontSize = 12.5.sp, lineHeight = 18.sp, color = palette.amberText)
                }
            }
        }
        SecondaryButton(stringResource(if (running) R.string.check_running else R.string.check_run), Modifier.fillMaxWidth(), enabled = !running) {
            running = true
            scope.launch {
                checks = withContext(Dispatchers.IO) { ConnectionCheck.run(context) }
                running = false
            }
        }
    }
}
