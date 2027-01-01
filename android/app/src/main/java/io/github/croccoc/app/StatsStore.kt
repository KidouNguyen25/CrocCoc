package io.github.croccoc.app

import android.content.Context
import org.json.JSONObject
import java.time.LocalDate

data class DayStats(
    val sentBytes: Long = 0,
    val receivedBytes: Long = 0,
    val sentCount: Int = 0,
    val receivedCount: Int = 0,
    val failedCount: Int = 0,
) {
    operator fun plus(other: DayStats) = DayStats(
        sentBytes + other.sentBytes,
        receivedBytes + other.receivedBytes,
        sentCount + other.sentCount,
        receivedCount + other.receivedCount,
        failedCount + other.failedCount,
    )
}

data class StatsSnapshot(val days: List<Pair<LocalDate, DayStats>>, val total: DayStats, val bestBytesPerSec: Long)

/** Totals per local day. Only numbers are kept: no names, codes or devices. */
class TransferStats(
    private val today: () -> LocalDate = LocalDate::now,
    private val onPersist: (String) -> Unit = {},
) {
    private val days = sortedMapOf<LocalDate, DayStats>()
    private var best = 0L

    @Synchronized
    fun load(raw: String) {
        days.clear()
        best = 0
        runCatching {
            val root = JSONObject(raw)
            best = root.optLong("bestBytesPerSec")
            val stored = root.getJSONObject("days")
            stored.keys().forEach { key ->
                val day = stored.getJSONObject(key)
                days[LocalDate.parse(key)] = DayStats(
                    day.optLong("sentBytes"), day.optLong("receivedBytes"),
                    day.optInt("sentCount"), day.optInt("receivedCount"), day.optInt("failedCount"),
                )
            }
        }
    }

    @Synchronized
    fun record(sent: Boolean, ok: Boolean, bytes: Long, bytesPerSec: Long) {
        val change = when {
            !ok -> DayStats(failedCount = 1)
            sent -> DayStats(sentBytes = bytes, sentCount = 1)
            else -> DayStats(receivedBytes = bytes, receivedCount = 1)
        }
        val date = today()
        days[date] = (days[date] ?: DayStats()) + change
        if (ok) best = maxOf(best, bytesPerSec)
        days.keys.removeAll { it <= date.minusDays(KEEP_DAYS) }
        save()
    }

    @Synchronized
    fun snapshot(): StatsSnapshot {
        val date = today()
        val recent = (13L downTo 0L).map { date.minusDays(it) }.map { it to (days[it] ?: DayStats()) }
        return StatsSnapshot(recent, days.values.fold(DayStats(), DayStats::plus), best)
    }

    @Synchronized
    fun reset() {
        days.clear()
        best = 0
        save()
    }

    private fun save() {
        val stored = JSONObject()
        days.forEach { (date, day) ->
            stored.put(
                date.toString(),
                JSONObject().put("sentBytes", day.sentBytes).put("receivedBytes", day.receivedBytes)
                    .put("sentCount", day.sentCount).put("receivedCount", day.receivedCount)
                    .put("failedCount", day.failedCount),
            )
        }
        onPersist(JSONObject().put("bestBytesPerSec", best).put("days", stored).toString())
    }

    private companion object {
        const val KEEP_DAYS = 90L
    }
}

object StatsStore {
    private var stats: TransferStats? = null

    @Synchronized
    fun get(context: Context): TransferStats = stats ?: run {
        val prefs = context.applicationContext.getSharedPreferences("croccoc_stats", Context.MODE_PRIVATE)
        TransferStats(onPersist = { prefs.edit().putString("stats", it).apply() })
            .also { it.load(prefs.getString("stats", "").orEmpty()); stats = it }
    }
}
