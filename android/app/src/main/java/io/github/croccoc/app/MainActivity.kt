package io.github.croccoc.app

import android.Manifest
import android.content.ClipData
import android.content.ClipDescription
import android.content.ClipboardManager
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.PersistableBundle
import android.text.format.Formatter
import androidx.activity.ComponentActivity
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Button
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Tab
import androidx.compose.material3.TabRow
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import java.text.DateFormat
import java.util.Date

private val gold = Color(0xFFFFC247)
private val goldInk = Color(0xFF23190B)
private val darkColors = darkColorScheme(
    primary = gold, onPrimary = goldInk, background = Color(0xFF141719), surface = Color(0xFF1E2326),
    onBackground = Color(0xFFF1F2EE), onSurface = Color(0xFFF1F2EE),
)
private val lightColors = lightColorScheme(primary = Color(0xFF7A5300), onPrimary = Color.White)

class MainActivity : ComponentActivity() {
    private val sources = mutableStateListOf<Source>()
    private var tab by mutableIntStateOf(1)

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        if (savedInstanceState == null) {
            Transfers.cleanUp(this)
            takeShared(intent)
        }
        setContent { App() }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        takeShared(intent)
    }

    /**
     * Items from the share sheet only fill the send list; the user still presses
     * send. Only content from other apps is accepted, never a file path or our
     * own provider, so another app cannot make CrocCoc send its private files.
     */
    private fun takeShared(intent: Intent?) {
        if (intent?.action != Intent.ACTION_SEND && intent?.action != Intent.ACTION_SEND_MULTIPLE) return
        @Suppress("DEPRECATION")
        val uris: List<Uri> = if (intent.action == Intent.ACTION_SEND) {
            listOfNotNull(intent.getParcelableExtra(Intent.EXTRA_STREAM) as? Uri)
        } else {
            intent.getParcelableArrayListExtra<Uri>(Intent.EXTRA_STREAM).orEmpty()
        }
        val safe = uris.filter { it.scheme == "content" && it.authority?.startsWith(packageName) != true }
        safe.take(Files.MAX_ITEMS).forEach { uri -> runCatching { sources.add(Files.describe(this, uri)) } }
        if (uris.isEmpty()) {
            intent.getStringExtra(Intent.EXTRA_TEXT)?.takeIf { it.isNotEmpty() }
                ?.let { sources.add(Source("text.txt", text = it)) }
        }
        tab = 1
    }

    @Composable
    private fun App() {
        val settings = remember { Settings(this) }
        var theme by remember { mutableStateOf(settings.theme) }
        val dark = theme == "dark" || (theme == "system" && isSystemInDarkTheme())
        val notifications = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) {}
        LaunchedEffect(Unit) {
            if (Build.VERSION.SDK_INT >= 33) notifications.launch(Manifest.permission.POST_NOTIFICATIONS)
        }
        MaterialTheme(colorScheme = if (dark) darkColors else lightColors) {
            Scaffold(
                bottomBar = {
                    TabRow(selectedTabIndex = tab, modifier = Modifier.navigationBarsPadding()) {
                        listOf(R.string.tab_transfers, R.string.tab_home, R.string.tab_settings).forEachIndexed { index, label ->
                            Tab(selected = tab == index, onClick = { tab = index }, text = { Text(stringResource(label)) })
                        }
                    }
                },
            ) { padding ->
                val modifier = Modifier.fillMaxSize().padding(padding).padding(horizontal = 16.dp)
                when (tab) {
                    0 -> TransfersScreen(settings, modifier)
                    1 -> HomeScreen(modifier)
                    else -> SettingsScreen(settings, theme, { theme = it; settings.theme = it }, modifier)
                }
            }
        }
    }

    @Composable
    private fun HomeScreen(modifier: Modifier) {
        val context = LocalContext.current
        var code by rememberSaveable { mutableStateOf("") }
        val files = rememberLauncherForActivityResult(ActivityResultContracts.OpenMultipleDocuments()) { uris ->
            uris.forEach { runCatching { sources.add(Files.describe(context, it)) } }
        }
        val folder = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocumentTree()) { uri ->
            if (uri != null) runCatching { sources.add(Files.describeFolder(context, uri)) }
        }
        val session = Transfers.session
        LazyColumn(modifier, verticalArrangement = Arrangement.spacedBy(8.dp)) {
            if (session.phase != Phase.IDLE) {
                item { SessionCard(session) }
            } else {
                item { Text(stringResource(R.string.send), style = MaterialTheme.typography.titleLarge) }
                item {
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        OutlinedButton(onClick = { files.launch(arrayOf("*/*")) }) { Text(stringResource(R.string.pick_files)) }
                        OutlinedButton(onClick = { folder.launch(null) }) { Text(stringResource(R.string.pick_folder)) }
                    }
                }
                if (sources.isNotEmpty()) {
                    item { Text(stringResource(R.string.selected_items, sources.size)) }
                    items(sources) { source ->
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                            Text(source.name + if (source.folder) "/" else "", Modifier.weight(1f).padding(top = 12.dp))
                            TextButton(onClick = { sources.remove(source) }) { Text(stringResource(R.string.remove)) }
                        }
                    }
                    item {
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            Button(onClick = { Transfers.send(context, sources.toList()); sources.clear() }) {
                                Text(stringResource(R.string.start_send))
                            }
                            TextButton(onClick = { sources.clear() }) { Text(stringResource(R.string.clear_list)) }
                        }
                    }
                }
                item { HorizontalDivider(Modifier.padding(vertical = 8.dp)) }
                item { Text(stringResource(R.string.receive), style = MaterialTheme.typography.titleLarge) }
                item {
                    OutlinedTextField(
                        value = code, onValueChange = { code = it.take(200) }, modifier = Modifier.fillMaxWidth(),
                        label = { Text(stringResource(R.string.code_label)) },
                        placeholder = { Text(stringResource(R.string.code_hint)) },
                    )
                }
                item {
                    Button(onClick = { Transfers.receive(context, code); code = "" }, enabled = code.isNotBlank()) {
                        Text(stringResource(R.string.start_receive))
                    }
                }
            }
        }
    }

    @Composable
    private fun SessionCard(session: Session) {
        val context = LocalContext.current
        Column(Modifier.fillMaxWidth().padding(top = 16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(stringResource(phaseLabel(session.phase)), style = MaterialTheme.typography.titleLarge)
            if (session.error != 0) Text(stringResource(session.error, session.errorDetail), color = MaterialTheme.colorScheme.error)
            if (session.sending && session.running && session.code.isNotEmpty()) {
                Text(stringResource(R.string.code_label))
                Text(session.code, style = MaterialTheme.typography.bodyLarge)
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    OutlinedButton(onClick = { copyCode(session.code) }) { Text(stringResource(R.string.copy_code)) }
                    OutlinedButton(onClick = { shareCode(session.code) }) { Text(stringResource(R.string.share_code)) }
                }
            }
            if (session.total > 0 && session.running) {
                LinearProgressIndicator(
                    progress = { (session.done.toFloat() / session.total).coerceIn(0f, 1f) },
                    modifier = Modifier.fillMaxWidth(),
                )
                Text(
                    Formatter.formatFileSize(context, session.done) + " / " + Formatter.formatFileSize(context, session.total),
                )
            }
            if (session.phase == Phase.OFFER) {
                Text(
                    stringResource(
                        R.string.offer_summary,
                        session.offer.count { !it.directory },
                        Formatter.formatFileSize(context, session.total),
                    ),
                )
                session.offer.take(200).forEach { entry ->
                    Text(
                        if (entry.directory) entry.path + "/" else entry.path + "  " + Formatter.formatFileSize(context, entry.size),
                        style = MaterialTheme.typography.bodySmall,
                    )
                }
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Button(onClick = { Transfers.decide(context, true) }) { Text(stringResource(R.string.accept)) }
                    OutlinedButton(onClick = { Transfers.decide(context, false) }) { Text(stringResource(R.string.reject)) }
                }
            }
            if (session.savedTo.isNotEmpty()) Text(stringResource(R.string.saved_to, session.savedTo))
            if (session.running) {
                OutlinedButton(onClick = { Transfers.cancel(context) }, enabled = session.phase != Phase.FINISHING) {
                    Text(stringResource(R.string.cancel_session))
                }
            } else {
                Button(onClick = { Transfers.reset() }) { Text(stringResource(R.string.new_session)) }
            }
        }
    }

    @Composable
    private fun TransfersScreen(settings: Settings, modifier: Modifier) {
        var version by remember { mutableIntStateOf(0) }
        val session = Transfers.session
        val history = remember(version, session.phase) { settings.history() }
        val format = remember { DateFormat.getDateTimeInstance(DateFormat.SHORT, DateFormat.SHORT) }
        LazyColumn(modifier, verticalArrangement = Arrangement.spacedBy(8.dp)) {
            if (session.running) item { SessionCard(session) }
            item { Text(stringResource(R.string.history), style = MaterialTheme.typography.titleLarge, modifier = Modifier.padding(top = 16.dp)) }
            if (history.isEmpty()) item { Text(stringResource(R.string.history_empty)) }
            items(history) { item ->
                val direction = stringResource(if (item.sent) R.string.history_sent else R.string.history_received)
                val phase = runCatching { Phase.valueOf(item.phase) }.getOrDefault(Phase.FAILED)
                Text("$direction · ${stringResource(phaseLabel(phase))} · ${format.format(Date(item.at))}")
            }
            if (history.isNotEmpty()) {
                item {
                    TextButton(onClick = { settings.clearHistory(); version++ }) { Text(stringResource(R.string.history_clear)) }
                }
            }
        }
    }

    @Composable
    private fun SettingsScreen(settings: Settings, theme: String, onTheme: (String) -> Unit, modifier: Modifier) {
        var address by rememberSaveable { mutableStateOf(settings.relayAddress) }
        var password by remember { mutableStateOf(settings.relayPassword) }
        var message by remember { mutableIntStateOf(0) }
        LazyColumn(modifier, verticalArrangement = Arrangement.spacedBy(8.dp)) {
            item { Text(stringResource(R.string.settings_theme), style = MaterialTheme.typography.titleLarge, modifier = Modifier.padding(top = 16.dp)) }
            item {
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    listOf("system" to R.string.theme_system, "light" to R.string.theme_light, "dark" to R.string.theme_dark)
                        .forEach { (value, label) ->
                            if (value == theme) Button(onClick = {}) { Text(stringResource(label)) }
                            else OutlinedButton(onClick = { onTheme(value) }) { Text(stringResource(label)) }
                        }
                }
            }
            item { Text(stringResource(R.string.settings_relay), style = MaterialTheme.typography.titleLarge, modifier = Modifier.padding(top = 16.dp)) }
            item {
                OutlinedTextField(address, { address = it.trim() }, Modifier.fillMaxWidth(), singleLine = true,
                    label = { Text(stringResource(R.string.relay_address)) })
            }
            item {
                OutlinedTextField(password, { password = it }, Modifier.fillMaxWidth(), singleLine = true,
                    label = { Text(stringResource(R.string.relay_password)) },
                    visualTransformation = PasswordVisualTransformation())
            }
            item {
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Button(onClick = {
                        message = if (settings.saveRelay(address, password)) R.string.relay_saved else R.string.relay_invalid
                    }) { Text(stringResource(R.string.relay_save)) }
                    TextButton(onClick = {
                        settings.resetRelay()
                        address = settings.relayAddress
                        password = settings.relayPassword
                        message = R.string.relay_saved
                    }) { Text(stringResource(R.string.relay_reset)) }
                }
            }
            if (message != 0) item { Text(stringResource(message)) }
        }
    }

    private fun copyCode(code: String) {
        val clip = ClipData.newPlainText("CrocCoc", code)
        if (Build.VERSION.SDK_INT >= 33) {
            clip.description.extras = PersistableBundle().apply { putBoolean(ClipDescription.EXTRA_IS_SENSITIVE, true) }
        }
        getSystemService(ClipboardManager::class.java).setPrimaryClip(clip)
    }

    private fun shareCode(code: String) {
        val send = Intent(Intent.ACTION_SEND).setType("text/plain")
            .putExtra(Intent.EXTRA_TEXT, "Mã CrocCoc của tôi đây nhé:\n$code")
        startActivity(Intent.createChooser(send, null))
    }
}
