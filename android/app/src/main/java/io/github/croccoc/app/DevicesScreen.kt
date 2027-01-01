package io.github.croccoc.app

import android.content.Context
import android.content.Intent
import android.net.Uri
import android.text.format.DateUtils
import android.widget.Toast
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.withContext

private val WEB_LINK = Regex("https?://\\S+")

/** The queue kind of a typed text. */
fun textKind(text: String): String = when {
    WEB_LINK.matches(text.trim()) -> "url"
    text.trimStart().startsWith("BEGIN:VCARD", ignoreCase = true) -> "contact"
    else -> "text"
}

fun Context.toast(text: Int, vararg args: Any) = Toast.makeText(this, getString(text, *args), Toast.LENGTH_LONG).show()

fun deviceIcon(peer: TrustedPeer) = if (peer.platform == "android" || peer.platform == "ios") CrocIcons.Phone else CrocIcons.Laptop

/**
 * Sends at once when the only device is there and nothing else runs. Otherwise the queue
 * sends the items one after the other, as soon as each device is online.
 */
fun sendToPeers(context: Context, sources: List<Source>, peers: List<TrustedPeer>, zip: Boolean) {
    val single = peers.singleOrNull()
    if (single != null && single.deviceId in RingManager.online && Transfers.send(context, sources, single, zip)) return
    QueueRunner.add(context, sources, peers, zip) { ok -> context.toast(if (ok) R.string.queued else R.string.queue_failed) }
}

/** The online state of a paired device in words. */
@Composable
fun deviceStatus(peer: TrustedPeer): String {
    val online = RingManager.online[peer.deviceId]
    return when {
        peer.blocked -> stringResource(R.string.blocked)
        !peer.usable -> stringResource(R.string.pair_again)
        online?.busy == true -> stringResource(R.string.online_busy)
        online != null -> stringResource(R.string.online_now)
        peer.lastSeenAtMs > 0 -> stringResource(
            R.string.last_seen,
            DateUtils.getRelativeTimeSpanString(peer.lastSeenAtMs, System.currentTimeMillis(), DateUtils.MINUTE_IN_MILLIS).toString(),
        )
        else -> stringResource(R.string.offline)
    }
}

@Composable
fun rememberPeers(): List<TrustedPeer> {
    val context = LocalContext.current
    return remember(RingManager.revision, RingManager.online.keys) { IdentityStore.get(context).manager.listPeers() }
}

/** A paired device with its state. The row opens the device; the button sends. */
@Composable
fun DeviceCard(peer: TrustedPeer, onOpen: () -> Unit, onSend: () -> Unit) {
    val palette = LocalCrocPalette.current
    val online = peer.usable && peer.deviceId in RingManager.online
    Surface(
        color = palette.surface,
        shape = RoundedCornerShape(14.dp),
        border = BorderStroke(1.dp, if (online) palette.leafBorder else palette.border),
        modifier = Modifier.fillMaxWidth().clip(RoundedCornerShape(14.dp)).clickable(role = Role.Button, onClick = onOpen),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth().padding(14.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            IconBadge(
                icon = deviceIcon(peer),
                bg = if (online) palette.leafSoft else palette.inset,
                tint = if (online) palette.leaf else palette.muted,
                border = if (online) palette.leafBorder else palette.border,
            )
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
                Text(peer.displayName, fontSize = 14.5.sp, fontWeight = FontWeight.Bold, color = palette.ink, maxLines = 1, overflow = TextOverflow.Ellipsis)
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    Box(Modifier.size(7.dp).clip(CircleShape).background(if (online) palette.leaf else palette.borderStrong))
                    Text(deviceStatus(peer), fontSize = 12.sp, color = palette.faint, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
            }
            if (peer.usable) {
                Surface(
                    color = if (online) palette.amber else palette.hover,
                    shape = RoundedCornerShape(8.dp),
                    border = if (online) null else BorderStroke(1.dp, palette.borderStrong),
                    modifier = Modifier.clip(RoundedCornerShape(8.dp)).clickable(role = Role.Button, onClick = onSend),
                ) {
                    Text(
                        text = stringResource(R.string.send),
                        fontSize = 13.sp,
                        fontWeight = FontWeight.Bold,
                        color = if (online) palette.amberInk else palette.ink,
                        modifier = Modifier.padding(horizontal = 16.dp, vertical = 10.dp),
                    )
                }
            }
        }
    }
}

/** Chips to choose the devices that get something. */
@Composable
fun RecipientChips(peers: List<TrustedPeer>, chosen: List<String>, onToggle: (String) -> Unit) {
    val palette = LocalCrocPalette.current
    Row(Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        peers.forEach { peer ->
            val on = peer.deviceId in chosen
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(7.dp),
                modifier = Modifier
                    .clip(RoundedCornerShape(999.dp))
                    .background(if (on) palette.leafSoft else palette.inset)
                    .border(1.dp, if (on) palette.leaf else palette.border, RoundedCornerShape(999.dp))
                    .clickable(role = Role.Checkbox) { onToggle(peer.deviceId) }
                    .padding(horizontal = 14.dp, vertical = 10.dp),
            ) {
                Box(Modifier.size(7.dp).clip(CircleShape).background(if (peer.deviceId in RingManager.online) palette.leaf else palette.borderStrong))
                Text(peer.displayName, fontSize = 13.sp, fontWeight = FontWeight.SemiBold, color = if (on) palette.leaf else palette.ink, maxLines = 1)
            }
        }
    }
}

/** Texts from paired devices. They disappear when the app closes. */
@Composable
fun InboxCard() {
    val context = LocalContext.current
    val palette = LocalCrocPalette.current
    val items = RingManager.inbox
    if (items.isEmpty()) return
    SectionCard(borderColor = palette.leafBorder) {
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
            SectionTitle(stringResource(R.string.inbox_title, items.size))
            TextAction(stringResource(R.string.inbox_clear), palette.muted) { RingManager.clearInbox() }
        }
        items.take(5).forEachIndexed { index, item ->
            if (index > 0) HorizontalDivider(color = palette.border)
            Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                Text(
                    text = item.peerName + " · " + DateUtils.formatDateTime(context, item.atMs, DateUtils.FORMAT_SHOW_TIME),
                    fontSize = 12.sp,
                    color = palette.faint,
                )
                SelectionContainer {
                    Text(item.body, fontSize = 14.sp, lineHeight = 20.sp, color = palette.ink, maxLines = 6, overflow = TextOverflow.Ellipsis)
                }
                Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    TextAction(stringResource(R.string.copy_short), palette.leaf) { RingManager.copyText(context, item.body) }
                    val link = item.body.trim()
                    if (WEB_LINK.matches(link)) {
                        TextAction(stringResource(R.string.open_link), palette.leaf) {
                            runCatching { context.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(link))) }
                        }
                    }
                    TextAction(stringResource(R.string.remove), palette.muted) { RingManager.removeText(item.id) }
                }
            }
        }
    }
}

/** Sends a text, a link or the clipboard, at once or later. */
@Composable
fun TextScreen(initialText: String, initialPeer: String, onBack: () -> Unit, onSendWithCode: (String) -> Unit) {
    val context = LocalContext.current
    val palette = LocalCrocPalette.current
    val peers = rememberPeers().filter { it.usable }
    val chosen = remember { mutableStateListOf<String>().apply { if (initialPeer.isNotEmpty()) add(initialPeer) } }
    var text by rememberSaveable { mutableStateOf(initialText) }
    var pending by remember { mutableIntStateOf(0) }
    val recipients = peers.filter { it.deviceId in chosen }

    fun queue(peer: TrustedPeer): Boolean = runCatching {
        QueueStore.get(context).manager.enqueue(textKind(text), text.trim().take(60), text, 2, peer.deviceId, peer.displayName)
        RingManager.kick()
    }.isSuccess

    fun send() {
        val body = text
        val fits = body.toByteArray().size <= Ring.MAX_TEXT_BYTES
        val (now, later) = recipients.partition { fits && it.deviceId in RingManager.online }
        val stored = later.all(::queue)
        if (later.isNotEmpty()) context.toast(if (stored) R.string.queued else R.string.queue_failed)
        pending = now.size
        if (now.isEmpty() && stored) onBack()
        now.forEach { peer ->
            val kind = if (textKind(body) == "url") "url" else "text"
            RingManager.sendText(context, peer.deviceId, kind, body) { code ->
                pending--
                if (code.isEmpty()) context.toast(R.string.text_sent, peer.displayName) else context.toast(peerErrorText(code))
                if (pending == 0 && code.isEmpty()) onBack()
            }
        }
    }

    OverlayScreen(
        title = stringResource(R.string.quick_text),
        onBack = onBack,
        footer = {
            if (recipients.isEmpty()) {
                PrimaryButton(stringResource(R.string.start_send), Modifier.fillMaxWidth(), enabled = text.isNotBlank() && !Transfers.session.running) {
                    onSendWithCode(text)
                }
            } else {
                PrimaryButton(
                    label = if (recipients.size == 1) stringResource(R.string.send_to, recipients[0].displayName) else stringResource(R.string.send_to_many, recipients.size),
                    modifier = Modifier.fillMaxWidth(),
                    enabled = text.isNotBlank() && pending == 0,
                    onClick = ::send,
                )
            }
        },
    ) {
        OutlinedTextField(
            value = text,
            onValueChange = { text = it },
            modifier = Modifier.fillMaxWidth().heightIn(min = 160.dp, max = 320.dp),
            shape = RoundedCornerShape(12.dp),
            textStyle = TextStyle(fontSize = 15.sp, lineHeight = 21.sp, color = palette.ink),
            placeholder = { Text(stringResource(R.string.queue_placeholder), fontSize = 14.sp) },
            colors = OutlinedTextFieldDefaults.colors(
                focusedContainerColor = palette.surface,
                unfocusedContainerColor = palette.surface,
                focusedBorderColor = palette.leaf,
                unfocusedBorderColor = palette.borderStrong,
            ),
        )
        SecondaryButton(stringResource(R.string.paste_clipboard)) { context.pasteFromClipboard()?.let { text = it } }
        if (peers.isEmpty()) {
            Text(stringResource(R.string.text_no_peers), fontSize = 13.sp, lineHeight = 19.sp, color = palette.muted)
        } else {
            SectionTitle(stringResource(R.string.recipients))
            RecipientChips(peers, chosen) { if (!chosen.remove(it)) chosen.add(it) }
        }
    }
}

/** Everything about one paired device. */
@Composable
fun DeviceScreen(peerId: String, onBack: () -> Unit, onStarted: () -> Unit, onText: () -> Unit, onPair: () -> Unit) {
    val context = LocalContext.current
    val palette = LocalCrocPalette.current
    val manager = IdentityStore.get(context).manager
    val runtime = remember { RuntimeStore(context) }
    val peer = rememberPeers().firstOrNull { it.deviceId == peerId }
    if (peer == null) {
        LaunchedEffect(peerId) { onBack() }
        return
    }
    val online = peer.deviceId in RingManager.online
    var address by remember { mutableStateOf(peer.lastHost) }
    var note by remember { mutableIntStateOf(0) }
    var noteBad by remember { mutableStateOf(false) }
    var confirmRemove by remember { mutableStateOf(false) }

    fun send(sources: List<Source>) {
        if (sources.isEmpty()) return
        sendToPeers(context, sources, listOf(peer), runtime.smartZip)
        onStarted()
    }
    val files = rememberLauncherForActivityResult(ActivityResultContracts.OpenMultipleDocuments()) { uris ->
        send(uris.mapNotNull { runCatching { Files.describe(context, it) }.getOrNull() })
    }
    val folder = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocumentTree()) { uri ->
        send(listOfNotNull(uri?.let { runCatching { Files.describeFolder(context, it) }.getOrNull() }))
    }

    fun show(code: String, success: Int) {
        noteBad = code.isNotEmpty()
        note = if (code.isEmpty()) success else peerErrorText(code)
    }

    fun permit(next: PeerPermissions) {
        manager.setPeerTrust(peer.deviceId, next.autoReceive || next.clipboardSync, next)
        RingManager.peersChanged()
    }

    if (confirmRemove) {
        AlertDialog(
            onDismissRequest = { confirmRemove = false },
            containerColor = palette.surface,
            title = { Text(stringResource(R.string.remove_device_title, peer.displayName), color = palette.ink, fontSize = 18.sp, fontWeight = FontWeight.Bold) },
            text = { Text(stringResource(R.string.remove_device_body), color = palette.muted, fontSize = 14.sp) },
            confirmButton = {
                TextAction(stringResource(R.string.remove_device), palette.danger) {
                    manager.removePeer(peer.deviceId)
                    RingManager.peersChanged()
                    onBack()
                }
            },
            dismissButton = { TextAction(stringResource(R.string.cancel), palette.muted) { confirmRemove = false } },
        )
    }

    OverlayScreen(title = peer.displayName, onBack = onBack) {
        SectionCard(borderColor = if (online && peer.usable) palette.leafBorder else palette.border) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                IconBadge(
                    icon = deviceIcon(peer),
                    bg = if (online) palette.leafSoft else palette.inset,
                    tint = if (online) palette.leaf else palette.muted,
                    border = if (online) palette.leafBorder else palette.border,
                )
                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    Text(deviceStatus(peer), fontSize = 14.sp, fontWeight = FontWeight.SemiBold, color = palette.ink)
                    Text(peer.label, fontFamily = FontFamily.Monospace, fontSize = 12.sp, color = palette.faint)
                }
            }
            if (peer.usable) {
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    PrimaryButton(stringResource(R.string.pick_files), Modifier.weight(1f)) { files.launch(arrayOf("*/*")) }
                    SecondaryButton(stringResource(R.string.pick_folder), Modifier.weight(1f)) { folder.launch(null) }
                }
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    SecondaryButton(stringResource(R.string.send_text), Modifier.weight(1f), onClick = onText)
                    SecondaryButton(stringResource(R.string.find_device), Modifier.weight(1f), enabled = online) {
                        RingManager.findDevice(context, peer.deviceId) { show(it, R.string.find_started) }
                    }
                }
                if (!online) Text(stringResource(R.string.offline_hint), fontSize = 12.5.sp, lineHeight = 18.sp, color = palette.faint)
            } else if (!peer.blocked) {
                Text(stringResource(R.string.pair_again_hint), fontSize = 12.5.sp, lineHeight = 18.sp, color = palette.muted)
                PrimaryButton(stringResource(R.string.pair_device), Modifier.fillMaxWidth(), onClick = onPair)
            }
        }
        if (note != 0) Note(stringResource(note), danger = noteBad)

        if (peer.usable) {
            SectionCard {
                SectionTitle(stringResource(R.string.permissions))
                CrocToggleRow(stringResource(R.string.auto_receive_device), peer.permissions.autoReceive) {
                    permit(peer.permissions.copy(autoReceive = it))
                }
                if (peer.permissions.autoReceive) {
                    Segments(
                        listOf(100L shl 20 to "100 MB", 1L shl 30 to "1 GB", 10L shl 30 to "10 GB", 0L to stringResource(R.string.no_limit)),
                        peer.permissions.maxAutoBytes,
                    ) { permit(peer.permissions.copy(maxAutoBytes = it)) }
                    Text(stringResource(R.string.auto_receive_hint), fontSize = 12.5.sp, lineHeight = 18.sp, color = palette.faint)
                }
                HorizontalDivider(color = palette.border)
                CrocToggleRow(stringResource(R.string.clipboard_sync), peer.permissions.clipboardSync) {
                    permit(peer.permissions.copy(clipboardSync = it))
                }
            }
            SectionCard {
                SectionTitle(stringResource(R.string.address_title))
                Text(stringResource(R.string.address_hint), fontSize = 12.5.sp, lineHeight = 18.sp, color = palette.faint)
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                    OutlinedTextField(
                        value = address,
                        keyboardOptions = CodeKeyboard,
                        onValueChange = { address = it.take(64).trim() },
                        modifier = Modifier.weight(1f),
                        singleLine = true,
                        shape = RoundedCornerShape(10.dp),
                        textStyle = TextStyle(fontFamily = FontFamily.Monospace, fontSize = 14.sp, color = palette.ink),
                        placeholder = { Text("192.168.1.20", fontFamily = FontFamily.Monospace, fontSize = 14.sp) },
                    )
                    SecondaryButton(stringResource(R.string.connect), enabled = address.isNotEmpty()) {
                        RingManager.setAddress(context, peer.deviceId, address) { show(it, R.string.address_ok) }
                    }
                }
            }
        }
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            SecondaryButton(stringResource(if (peer.blocked) R.string.unblock else R.string.block), Modifier.weight(1f)) {
                manager.setPeerBlocked(peer.deviceId, !peer.blocked)
                RingManager.peersChanged()
            }
            SecondaryButton(stringResource(R.string.remove_device), Modifier.weight(1f), danger = true) { confirmRemove = true }
        }
    }
}

/** Pairs by scanning the other device, or by showing the code of this phone to it. */
@Composable
fun PairScreen(onBack: () -> Unit, onPaired: () -> Unit) {
    val context = LocalContext.current
    val palette = LocalCrocPalette.current
    var showing by rememberSaveable { mutableStateOf(false) }
    var pasted by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var hint by remember { mutableIntStateOf(0) }
    var payload by remember { mutableStateOf("") }
    val known = remember { IdentityStore.get(context).manager.listPeers().filter { it.usable }.associate { it.deviceId to it.pairedAtMs } }
    val fresh = rememberPeers().firstOrNull { it.usable && known[it.deviceId] != it.pairedAtMs }

    // The other device scanned this phone's code and asked to pair.
    LaunchedEffect(fresh) {
        if (fresh != null && !busy) {
            context.toast(R.string.paired_with, fresh.displayName)
            onPaired()
        }
    }
    if (showing) {
        LaunchedEffect(Unit) {
            while (true) {
                payload = withContext(Dispatchers.IO) { runCatching { RingManager.pairingPayload(context) }.getOrDefault("") }
                // A code is valid for two minutes.
                delay(90_000)
            }
        }
    }

    fun pair(raw: String) {
        if (busy) return
        if (Scanned.parse(raw) !is Scanned.Pairing) {
            hint = R.string.not_a_pairing_code
            return
        }
        busy = true
        hint = R.string.pairing
        RingManager.pair(context, raw.trim()) { name, mutual, error ->
            if (error.isEmpty()) {
                context.toast(if (mutual) R.string.paired_with else R.string.paired_one_way, name)
                onPaired()
            } else {
                busy = false
                hint = peerErrorText(error)
            }
        }
    }

    OverlayScreen(title = stringResource(R.string.pair_title), onBack = onBack) {
        Segments(
            listOf(false to stringResource(R.string.pair_scan), true to stringResource(R.string.pair_show)),
            showing,
        ) { showing = it }
        if (showing) {
            SectionCard {
                Box(Modifier.fillMaxWidth(), contentAlignment = Alignment.Center) {
                    if (payload.isNotEmpty()) QrCodeCard(payload, Modifier.size(300.dp))
                }
                Text(stringResource(R.string.pair_show_hint), fontSize = 13.sp, lineHeight = 19.sp, color = palette.muted)
                SecondaryButton(stringResource(R.string.pair_copy), Modifier.fillMaxWidth(), enabled = payload.isNotEmpty()) {
                    RingManager.copyText(context, payload)
                }
            }
        } else {
            ScannerCard(hint = stringResource(R.string.pair_scan_hint), message = if (hint == 0) "" else stringResource(hint)) { pair(it) }
            SectionCard {
                Text(stringResource(R.string.pair_paste_hint), fontSize = 13.sp, lineHeight = 19.sp, color = palette.muted)
                OutlinedTextField(
                    value = pasted,
                    keyboardOptions = CodeKeyboard,
                    onValueChange = { pasted = it.take(4096) },
                    modifier = Modifier.fillMaxWidth(),
                    singleLine = true,
                    shape = RoundedCornerShape(10.dp),
                    textStyle = TextStyle(fontFamily = FontFamily.Monospace, fontSize = 13.sp, color = palette.ink),
                    placeholder = { Text(stringResource(R.string.pair_paste_field), fontSize = 13.sp) },
                )
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    SecondaryButton(stringResource(R.string.paste_code), Modifier.weight(1f)) { context.pasteFromClipboard()?.let { pasted = it.take(4096) } }
                    PrimaryButton(stringResource(R.string.pair_device), Modifier.weight(1f), enabled = pasted.isNotBlank() && !busy) { pair(pasted) }
                }
                if (pasted.isNotBlank() && hint != 0 && hint != R.string.pairing) Note(stringResource(hint), danger = true)
            }
        }
    }
}
