package io.github.croccoc.app

import android.Manifest
import android.app.LocaleManager
import android.app.TimePickerDialog
import android.content.ClipData
import android.content.ClipDescription
import android.content.ClipboardManager
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.LocaleList
import android.os.PersistableBundle
import android.os.StatFs
import android.text.format.Formatter
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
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
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import java.text.DateFormat
import java.util.Date
import java.util.Locale

/** A screen that the user opened on top of the tabs. */
sealed interface Overlay {
    data object Receive : Overlay
    data object Pair : Overlay
    data class Device(val id: String) : Overlay
    data class Text(val peerId: String = "") : Overlay
}

class MainActivity : ComponentActivity() {
    private val sources = mutableStateListOf<Source>()
    private var tab by mutableIntStateOf(1) // Default Home (CC-UX01)
    private var overlay by mutableStateOf<Overlay?>(null)
    private var sharedText = ""

    /** False when the user left the code screen of a send that still runs. */
    private var showCode by mutableStateOf(true)

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        if (savedInstanceState == null) {
            Transfers.cleanUp(this)
            QueueRunner.cleanUp(this)
            takeShared(intent)
        }
        setContent { App() }
    }

    override fun onStart() {
        super.onStart()
        RingManager.enter(this)
        if (RuntimeStore(this).backgroundReady) TransferService.wake(this)
    }

    override fun onStop() {
        RingManager.leave(this)
        super.onStop()
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        takeShared(intent)
    }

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
            intent.getStringExtra(Intent.EXTRA_TEXT)?.takeIf { it.isNotEmpty() }?.let {
                sharedText = it
                overlay = Overlay.Text()
                return
            }
        }
        tab = 1
        overlay = null
    }

    /** Starts a send with a code and shows the code. */
    private fun sendWithCode(items: List<Source>, zip: Boolean = false) {
        showCode = true
        overlay = null
        if (!Transfers.send(this, items, zip = zip)) tab = 0
    }

    @Composable
    private fun App() {
        val settings = remember { Settings(this) }
        val runtime = remember { RuntimeStore(this) }
        val identityStore = remember { IdentityStore.get(this) }
        val queueStore = remember { QueueStore.get(this) }
        var theme by remember { mutableStateOf(settings.theme) }
        var onboardingDone by remember { mutableStateOf(runtime.onboardingDone) }
        var unlocked by remember { mutableStateOf(!runtime.hasPinLock) }
        var pinAttempt by remember { mutableStateOf("") }
        var pinError by remember { mutableStateOf(false) }
        var dataRevision by remember { mutableIntStateOf(0) }
        val dark = theme == "dark" || (theme == "system" && isSystemInDarkTheme())
        SideEffect {
            val transparent = android.graphics.Color.TRANSPARENT
            val barStyle = if (dark) {
                SystemBarStyle.dark(transparent)
            } else {
                SystemBarStyle.light(transparent, transparent)
            }
            enableEdgeToEdge(statusBarStyle = barStyle, navigationBarStyle = barStyle)
        }
        val session = Transfers.session
        val queueBadge = remember(queueStore.revision) {
            queueStore.manager.list().count { it.state in setOf("pending", "paused", "failed") }
        }
        val transferBadge = queueBadge + (if (session.running) 1 else 0)

        CrocCocTheme(dark = dark) {
            val palette = LocalCrocPalette.current

            if (RingManager.findingFrom.isNotEmpty()) {
                AlertDialog(
                    onDismissRequest = {},
                    containerColor = palette.surface,
                    title = { Text(stringResource(R.string.finding_title), color = palette.ink, fontWeight = FontWeight.Bold) },
                    text = { Text(stringResource(R.string.finding_from, RingManager.findingFrom), color = palette.muted, fontSize = 14.sp) },
                    confirmButton = { PrimaryButton(stringResource(R.string.stop_sound)) { RingManager.stopFinding() } },
                )
            }

            if (!onboardingDone) {
                OnboardingScreen(
                    identityStore = identityStore,
                    runtime = runtime,
                    onComplete = {
                        onboardingDone = true
                        RingManager.refresh(this@MainActivity)
                    },
                )
                return@CrocCocTheme
            }

            if (!unlocked) {
                PinLockScreen(
                    pinAttempt = pinAttempt,
                    pinError = pinError,
                    onPinChange = { pinAttempt = it.filter(Char::isDigit).take(8); pinError = false },
                    onUnlock = {
                        if (runtime.checkPin(pinAttempt)) unlocked = true else pinError = true
                    },
                )
                return@CrocCocTheme
            }

            Box(Modifier.fillMaxSize().background(palette.canvas)) {
                val current = overlay
                val codeScreen = session.sending && session.peerId.isEmpty() && session.phase != Phase.IDLE && showCode
                if (codeScreen) {
                    val leave = { if (session.running) { showCode = false; tab = 0 } else Transfers.reset() }
                    BackHandler(onBack = leave)
                    SendQrScreen(session = session, onBack = leave)
                } else if (current != null) {
                    BackHandler { overlay = null }
                    OverlayContent(current, runtime)
                } else Scaffold(
                    containerColor = palette.canvas,
                    bottomBar = {
                        FloatingPillDock(
                            tab = tab,
                            badgeCount = transferBadge,
                            onSelect = { tab = it },
                        )
                    },
                ) { padding ->
                    val contentModifier = Modifier
                        .fillMaxSize()
                        .statusBarsPadding()
                        .padding(bottom = padding.calculateBottomPadding())
                        .padding(horizontal = 16.dp)
                    when (tab) {
                        0 -> TransfersScreen(settings, runtime, queueStore, dataRevision, { dataRevision++ }, contentModifier)
                        1 -> HomeScreen(
                            identityStore = identityStore,
                            runtime = runtime,
                            onOpenTransfers = { tab = 0 },
                            modifier = contentModifier,
                        )
                        else -> SettingsScreen(
                            settings = settings,
                            runtime = runtime,
                            identityStore = identityStore,
                            theme = theme,
                            onTheme = { theme = it; settings.theme = it },
                            modifier = contentModifier,
                        )
                    }
                }

                // M5 · Incoming Offer Modal Bottom Sheet
                if (session.phase == Phase.OFFER) {
                    OfferBottomSheet(
                        session = session,
                        runtime = runtime,
                    )
                }
            }
        }
    }

    @Composable
    private fun OverlayContent(current: Overlay, runtime: RuntimeStore) {
        when (current) {
            Overlay.Receive -> ReceiveScreen(
                runtime = runtime,
                onBack = { overlay = null },
                onConnect = { code ->
                    overlay = null
                    tab = 0
                    Transfers.receive(this, code)
                },
            )
            Overlay.Pair -> PairScreen(onBack = { overlay = null }, onPaired = { overlay = null; tab = 1 })
            is Overlay.Device -> DeviceScreen(
                peerId = current.id,
                onBack = { overlay = null },
                onStarted = { overlay = null; tab = 0 },
                onText = { sharedText = ""; overlay = Overlay.Text(current.id) },
                onPair = { overlay = Overlay.Pair },
            )
            is Overlay.Text -> TextScreen(
                initialText = sharedText,
                initialPeer = current.peerId,
                onBack = { overlay = null },
                onSendWithCode = { text ->
                    val name = when (textKind(text)) { "url" -> "link.txt"; "contact" -> "contact.vcf"; else -> "message.txt" }
                    sendWithCode(listOf(Source(name, text = text)))
                },
            )
        }
    }

    // === M1 · ONBOARDING ===
    @Composable
    private fun OnboardingScreen(
        identityStore: IdentityStore,
        runtime: RuntimeStore,
        onComplete: () -> Unit,
    ) {
        val context = LocalContext.current
        val palette = LocalCrocPalette.current
        var deviceName by remember { mutableStateOf(identityStore.manager.displayName) }
        var notifGranted by remember {
            mutableStateOf(
                Build.VERSION.SDK_INT < 33 ||
                    context.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED,
            )
        }
        var lanEnabled by remember { mutableStateOf(runtime.autoDiscovery) }
        val notifLauncher = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
            notifGranted = granted
        }
        var cameraGranted by remember {
            mutableStateOf(context.checkSelfPermission(Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED)
        }
        val cameraLauncher = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { cameraGranted = it }
        val shortId = remember { "CC-" + identityStore.manager.deviceId.take(4).uppercase(Locale.ROOT) }

        Column(
            modifier = Modifier
                .fillMaxSize()
                .background(palette.canvas)
                .statusBarsPadding()
                .navigationBarsPadding()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 22.dp, vertical = 24.dp),
            verticalArrangement = Arrangement.SpaceBetween,
        ) {
            Column(verticalArrangement = Arrangement.spacedBy(18.dp)) {
                Spacer(Modifier.height(10.dp))
                BrandMarkRow(sizeDp = 42, wordSizeSp = 24)
                Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    Text(
                        text = stringResource(R.string.onboarding_title),
                        fontSize = 26.sp,
                        fontWeight = FontWeight.Bold,
                        color = palette.ink,
                        letterSpacing = (-0.5).sp,
                    )
                    Text(
                        text = stringResource(R.string.onboarding_desc),
                        fontSize = 13.5.sp,
                        lineHeight = 19.sp,
                        color = palette.muted,
                    )
                }

                Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    Text(
                        text = stringResource(R.string.device_name),
                        fontSize = 12.sp,
                        fontWeight = FontWeight.SemiBold,
                        color = palette.muted,
                    )
                    Surface(
                        color = palette.surface,
                        shape = RoundedCornerShape(14.dp),
                        border = BorderStroke(1.dp, palette.leafBorder),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Row(
                            modifier = Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 4.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            OutlinedTextField(
                                value = deviceName,
                                onValueChange = { deviceName = it.take(48) },
                                modifier = Modifier.weight(1f),
                                singleLine = true,
                                colors = OutlinedTextFieldDefaults.colors(
                                    focusedBorderColor = Color.Transparent,
                                    unfocusedBorderColor = Color.Transparent,
                                    focusedContainerColor = Color.Transparent,
                                    unfocusedContainerColor = Color.Transparent,
                                    focusedTextColor = palette.ink,
                                    unfocusedTextColor = palette.ink,
                                ),
                            )
                            Text(
                                text = shortId,
                                fontFamily = FontFamily.Monospace,
                                fontSize = 11.sp,
                                fontWeight = FontWeight.SemiBold,
                                color = palette.leaf,
                            )
                        }
                    }
                }

                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    Text(
                        text = stringResource(R.string.onboarding_perms),
                        fontSize = 12.sp,
                        fontWeight = FontWeight.SemiBold,
                        color = palette.muted,
                    )
                    PermissionCard(
                        title = stringResource(R.string.perm_lan_title),
                        desc = stringResource(R.string.perm_lan_desc),
                        actionLabel = stringResource(if (lanEnabled) R.string.perm_enabled else R.string.perm_grant),
                        granted = lanEnabled,
                        onClick = { lanEnabled = !lanEnabled; runtime.autoDiscovery = lanEnabled },
                    )
                    PermissionCard(
                        title = stringResource(R.string.perm_notif_title),
                        desc = stringResource(R.string.perm_notif_desc),
                        actionLabel = stringResource(if (notifGranted) R.string.perm_enabled else R.string.perm_grant),
                        granted = notifGranted,
                        onClick = {
                            if (Build.VERSION.SDK_INT >= 33) notifLauncher.launch(Manifest.permission.POST_NOTIFICATIONS)
                            else notifGranted = true
                        },
                    )
                    PermissionCard(
                        title = stringResource(R.string.perm_camera_title),
                        desc = stringResource(R.string.perm_camera_desc),
                        actionLabel = stringResource(if (cameraGranted) R.string.perm_enabled else R.string.perm_grant),
                        granted = cameraGranted,
                        onClick = { if (!cameraGranted) cameraLauncher.launch(Manifest.permission.CAMERA) },
                    )
                }
            }

            Column(
                modifier = Modifier.fillMaxWidth().padding(top = 24.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Text(
                    text = stringResource(R.string.onboarding_reassure),
                    fontSize = 12.sp,
                    color = palette.leaf,
                    textAlign = TextAlign.Center,
                )
                Button(
                    onClick = {
                        runCatching { identityStore.manager.updateDisplayName(deviceName.ifBlank { identityStore.manager.defaultName }) }
                        runtime.onboardingDone = true
                        onComplete()
                    },
                    modifier = Modifier.fillMaxWidth().height(50.dp),
                    shape = RoundedCornerShape(12.dp),
                    colors = ButtonDefaults.buttonColors(containerColor = palette.amber, contentColor = palette.amberInk),
                ) {
                    Text(stringResource(R.string.get_started), fontSize = 14.5.sp, fontWeight = FontWeight.Bold)
                }
                TextButton(
                    onClick = {
                        runtime.onboardingDone = true
                        onComplete()
                    },
                ) {
                    Text(stringResource(R.string.skip_setup), fontSize = 12.5.sp, color = palette.muted)
                }
            }
        }
    }

    @Composable
    private fun PermissionCard(
        title: String,
        desc: String,
        actionLabel: String,
        granted: Boolean,
        onClick: () -> Unit,
    ) {
        val palette = LocalCrocPalette.current
        Surface(
            color = palette.surface,
            shape = RoundedCornerShape(14.dp),
            border = BorderStroke(1.dp, if (granted) palette.leafBorder else palette.border),
            modifier = Modifier.fillMaxWidth(),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth().padding(14.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    Text(title, fontSize = 13.5.sp, fontWeight = FontWeight.SemiBold, color = palette.ink)
                    Text(desc, fontSize = 11.5.sp, color = palette.faint, lineHeight = 16.sp)
                }
                Surface(
                    color = if (granted) palette.leafSoft else palette.hover,
                    shape = RoundedCornerShape(8.dp),
                    border = BorderStroke(1.dp, if (granted) palette.leafBorder else palette.borderStrong),
                    modifier = Modifier.clip(RoundedCornerShape(8.dp)).clickable(onClick = onClick),
                ) {
                    Text(
                        text = actionLabel,
                        fontSize = 11.5.sp,
                        fontWeight = FontWeight.SemiBold,
                        color = if (granted) palette.leaf else palette.muted,
                        modifier = Modifier.padding(horizontal = 10.dp, vertical = 6.dp),
                    )
                }
            }
        }
    }

    @Composable
    private fun PinLockScreen(
        pinAttempt: String,
        pinError: Boolean,
        onPinChange: (String) -> Unit,
        onUnlock: () -> Unit,
    ) {
        val palette = LocalCrocPalette.current
        Box(
            Modifier.fillMaxSize().background(palette.canvas).statusBarsPadding().navigationBarsPadding().padding(24.dp),
            contentAlignment = Alignment.Center,
        ) {
            SectionCard {
                BrandMarkRow(sizeDp = 32, wordSizeSp = 19)
                Text(stringResource(R.string.pin_lock_title), fontSize = 20.sp, fontWeight = FontWeight.Bold, color = palette.ink)
                OutlinedTextField(
                    value = pinAttempt,
                    keyboardOptions = PinKeyboard,
                    onValueChange = onPinChange,
                    modifier = Modifier.fillMaxWidth(),
                    singleLine = true,
                    shape = RoundedCornerShape(10.dp),
                    visualTransformation = PasswordVisualTransformation(),
                    label = { Text(stringResource(R.string.pin_hint)) },
                )
                if (pinError) Text(stringResource(R.string.pin_wrong), color = palette.danger, fontSize = 12.sp)
                Button(
                    onClick = onUnlock,
                    modifier = Modifier.fillMaxWidth().height(48.dp),
                    shape = RoundedCornerShape(12.dp),
                    colors = ButtonDefaults.buttonColors(containerColor = palette.amber, contentColor = palette.amberInk),
                ) { Text(stringResource(R.string.pin_unlock), fontWeight = FontWeight.Bold) }
            }
        }
    }

    // === FLOATING PILL DOCK (FigCraft Style 1: Truyền nhận – Home – Cài đặt) ===
    @Composable
    private fun FloatingPillDock(tab: Int, badgeCount: Int, onSelect: (Int) -> Unit) {
        val palette = LocalCrocPalette.current
        val items = listOf(
            Triple(0, R.string.tab_transfers, CrocIcons.Transfers),
            Triple(1, R.string.tab_home, CrocIcons.Home),
            Triple(2, R.string.tab_settings, CrocIcons.Settings),
        )
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .navigationBarsPadding()
                .padding(horizontal = 16.dp, vertical = 10.dp),
            contentAlignment = Alignment.Center,
        ) {
            Surface(
                color = palette.chrome,
                shape = RoundedCornerShape(999.dp),
                border = BorderStroke(1.dp, palette.border),
                modifier = Modifier
                    .fillMaxWidth()
                    .shadow(
                        elevation = 6.dp,
                        shape = RoundedCornerShape(999.dp),
                        ambientColor = Color.Black.copy(alpha = 0.08f),
                        spotColor = Color.Black.copy(alpha = 0.14f),
                    ),
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth().padding(6.dp),
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    items.forEach { (index, labelRes, icon) ->
                        val selected = tab == index
                        Box(
                            contentAlignment = Alignment.Center,
                            modifier = Modifier
                                .weight(1f)
                                .height(54.dp)
                                .clip(RoundedCornerShape(999.dp))
                                .background(if (selected) palette.leafSoft else Color.Transparent)
                                .clickable { onSelect(index) },
                        ) {
                            Column(
                                horizontalAlignment = Alignment.CenterHorizontally,
                                verticalArrangement = Arrangement.spacedBy(2.dp),
                            ) {
                                Box {
                                    Icon(
                                        imageVector = icon,
                                        contentDescription = stringResource(labelRes),
                                        tint = if (selected) palette.leaf else palette.faint,
                                        modifier = Modifier.size(20.dp),
                                    )
                                    if (index == 0 && badgeCount > 0) {
                                        Box(
                                            modifier = Modifier
                                                .align(Alignment.TopEnd)
                                                .offset(x = 6.dp, y = (-3).dp)
                                                .size(8.dp)
                                                .clip(CircleShape)
                                                .background(palette.amber),
                                        )
                                    }
                                }
                                Text(
                                    text = stringResource(labelRes),
                                    fontSize = 11.sp,
                                    fontWeight = if (selected) FontWeight.Bold else FontWeight.Medium,
                                    color = if (selected) palette.leaf else palette.faint,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                        }
                    }
                }
            }
        }
    }

    // === M2 / M8 · HOME (DEFAULT) ===
    @Composable
    private fun HomeScreen(
        identityStore: IdentityStore,
        runtime: RuntimeStore,
        onOpenTransfers: () -> Unit,
        modifier: Modifier,
    ) {
        val context = LocalContext.current
        val palette = LocalCrocPalette.current
        var visibility by remember { mutableStateOf(identityStore.manager.visibility) }
        var smartZip by remember { mutableStateOf(runtime.smartZip) }
        val chosen = remember { mutableStateListOf<String>() }
        val files = rememberLauncherForActivityResult(ActivityResultContracts.OpenMultipleDocuments()) { uris ->
            uris.forEach { runCatching { sources.add(Files.describe(context, it)) } }
        }
        val folder = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocumentTree()) { uri ->
            if (uri != null) runCatching { sources.add(Files.describeFolder(context, uri)) }
        }
        val session = Transfers.session
        val peers = rememberPeers().filterNot { it.blocked }
            .sortedBy { if (it.deviceId in RingManager.online) 0 else 1 }
        val usable = peers.filter { it.usable }
        val recipients = usable.filter { it.deviceId in chosen }
        val nearby = RingManager.nearby

        val visText = when (visibility) {
            VISIBILITY_TRUSTED -> stringResource(R.string.vis_trusted)
            VISIBILITY_HIDDEN -> stringResource(R.string.vis_hidden)
            else -> stringResource(R.string.vis_everyone)
        }

        LazyColumn(
            modifier = modifier,
            contentPadding = PaddingValues(top = 14.dp, bottom = 20.dp),
            verticalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            // Top Brand + Visibility Pill
            item {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    BrandMarkRow(sizeDp = 30, wordSizeSp = 18)
                    StatusPill(
                        label = visText,
                        dotColor = if (visibility == VISIBILITY_HIDDEN) palette.faint else palette.leaf,
                        bg = if (visibility == VISIBILITY_HIDDEN) palette.hover else palette.leafSoft,
                        fg = if (visibility == VISIBILITY_HIDDEN) palette.muted else palette.leaf,
                        border = if (visibility == VISIBILITY_HIDDEN) palette.border else palette.leafBorder,
                        modifier = Modifier.clickable {
                            val next = when (visibility) {
                                VISIBILITY_EVERYONE -> VISIBILITY_TRUSTED
                                VISIBILITY_TRUSTED -> VISIBILITY_HIDDEN
                                else -> VISIBILITY_EVERYONE
                            }
                            visibility = next
                            identityStore.manager.updateVisibility(next)
                            RingManager.refresh(context)
                        },
                    )
                }
            }

            // Hero Headline
            item {
                Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    Text(
                        text = stringResource(R.string.home_ready_title),
                        fontSize = 24.sp,
                        fontWeight = FontWeight.Bold,
                        color = palette.ink,
                        letterSpacing = (-0.5).sp,
                    )
                    Text(
                        text = stringResource(R.string.home_subtitle, identityStore.manager.displayName),
                        fontSize = 13.sp,
                        color = palette.faint,
                    )
                }
            }

            // Quick Actions
            item {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        PrimaryButton(stringResource(R.string.pick_files), Modifier.weight(1f)) { files.launch(arrayOf("*/*")) }
                        SecondaryButton(stringResource(R.string.pick_folder), Modifier.weight(1f)) { folder.launch(null) }
                    }
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        SecondaryButton(stringResource(R.string.quick_text), Modifier.weight(1f)) {
                            sharedText = ""
                            overlay = Overlay.Text()
                        }
                        SecondaryButton(stringResource(R.string.quick_receive), Modifier.weight(1f)) { overlay = Overlay.Receive }
                    }
                }
            }

            // Selected Items Tray (shown for picker or Android Share Menu data-first flow)
            if (sources.isNotEmpty()) {
                item {
                    SectionCard(borderColor = palette.leafBorder) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.SpaceBetween,
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Text(
                                text = stringResource(R.string.selected_items, sources.size),
                                fontSize = 13.5.sp,
                                fontWeight = FontWeight.Bold,
                                color = palette.ink,
                            )
                            TextAction(stringResource(R.string.clear_list), palette.danger) { sources.clear() }
                        }
                        // A long list stays readable; every item is still sent.
                        sources.take(8).forEach { src ->
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                Icon(
                                    imageVector = if (src.folder) CrocIcons.Folder else CrocIcons.File,
                                    contentDescription = null,
                                    tint = if (src.folder) palette.leaf else palette.muted,
                                    modifier = Modifier.size(16.dp),
                                )
                                Text(
                                    text = src.name + if (src.folder) "/" else "",
                                    fontSize = 13.sp,
                                    color = palette.ink,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                    modifier = Modifier.weight(1f),
                                )
                                IconButton(onClick = { sources.remove(src) }, modifier = Modifier.size(36.dp)) {
                                    Icon(CrocIcons.Close, contentDescription = stringResource(R.string.remove), tint = palette.faint, modifier = Modifier.size(14.dp))
                                }
                            }
                        }
                        if (sources.size > 8) {
                            Text(stringResource(R.string.more_items, sources.size - 8), fontSize = 12.5.sp, color = palette.faint)
                        }
                        if (usable.isNotEmpty()) {
                            HorizontalDivider(color = palette.border)
                            SectionTitle(stringResource(R.string.recipients))
                            RecipientChips(usable, chosen) { if (!chosen.remove(it)) chosen.add(it) }
                        }
                        CrocToggleRow(stringResource(R.string.smart_zip), smartZip) { smartZip = it; runtime.smartZip = it }
                        if (recipients.isEmpty()) {
                            PrimaryButton(stringResource(R.string.start_send), Modifier.fillMaxWidth(), enabled = !session.running) {
                                sendWithCode(sources.toList(), smartZip)
                                sources.clear()
                            }
                        } else {
                            PrimaryButton(
                                label = if (recipients.size == 1) stringResource(R.string.send_to, recipients[0].displayName) else stringResource(R.string.send_to_many, recipients.size),
                                modifier = Modifier.fillMaxWidth(),
                            ) {
                                sendToPeers(context, sources.toList(), recipients, smartZip)
                                sources.clear()
                                onOpenTransfers()
                            }
                            if (recipients.any { it.deviceId !in RingManager.online }) {
                                Text(stringResource(R.string.offline_hint), fontSize = 12.5.sp, lineHeight = 18.sp, color = palette.faint)
                            }
                        }
                    }
                }
            }

            // Active Transfer Mini Banner
            if (session.running) {
                val pct = if (session.total > 0) ((session.done * 100) / session.total).coerceIn(0, 100) else 0
                val speed = if (session.speedBytesPerSec > 0) Formatter.formatShortFileSize(context, session.speedBytesPerSec) + "/s" else ""
                item {
                    Surface(
                        color = palette.surface,
                        shape = RoundedCornerShape(12.dp),
                        border = BorderStroke(1.dp, palette.amberBorder),
                        modifier = Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)).clickable(onClick = onOpenTransfers),
                    ) {
                        Row(
                            modifier = Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 14.dp),
                            horizontalArrangement = Arrangement.SpaceBetween,
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                Box(Modifier.size(8.dp).clip(CircleShape).background(palette.amber))
                                Text(
                                    text = "${stringResource(phaseLabel(session.phase))} · $pct%",
                                    fontSize = 13.sp,
                                    fontWeight = FontWeight.SemiBold,
                                    color = palette.ink,
                                )
                            }
                            if (speed.isNotEmpty()) {
                                Text(speed, fontFamily = FontFamily.Monospace, fontSize = 12.sp, fontWeight = FontWeight.Bold, color = palette.amberText)
                            }
                        }
                    }
                }
            }

            if (RingManager.inbox.isNotEmpty()) item { InboxCard() }

            // Paired Devices
            item {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    SectionTitle(stringResource(R.string.my_devices, usable.count { it.deviceId in RingManager.online }))
                    if (peers.isNotEmpty()) TextAction(stringResource(R.string.pair_add), palette.leaf) { overlay = Overlay.Pair }
                }
            }
            if (!runtime.autoDiscovery) {
                item { Text(stringResource(R.string.discovery_off), fontSize = 12.5.sp, lineHeight = 18.sp, color = palette.amberText) }
            }
            if (peers.isEmpty()) {
                item {
                    SectionCard {
                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                            IconBadge(CrocIcons.Laptop, palette.inset, palette.muted, palette.border)
                            Text(stringResource(R.string.pair_hint), fontSize = 13.sp, color = palette.muted, lineHeight = 19.sp, modifier = Modifier.weight(1f))
                        }
                        SecondaryButton(stringResource(R.string.pair_title), Modifier.fillMaxWidth()) { overlay = Overlay.Pair }
                    }
                }
            } else {
                items(peers, key = { it.deviceId }) { peer ->
                    DeviceCard(
                        peer = peer,
                        onOpen = { overlay = Overlay.Device(peer.deviceId) },
                        onSend = {
                            if (sources.isEmpty()) {
                                overlay = Overlay.Device(peer.deviceId)
                            } else {
                                sendToPeers(context, sources.toList(), listOf(peer), smartZip)
                                sources.clear()
                                onOpenTransfers()
                            }
                        },
                    )
                }
            }
            if (nearby.isNotEmpty()) {
                item {
                    SectionCard {
                        SectionTitle(stringResource(R.string.nearby_header, nearby.size))
                        Text(nearby.joinToString("  "), fontFamily = FontFamily.Monospace, fontSize = 13.sp, color = palette.ink)
                        Text(stringResource(R.string.nearby_hint), fontSize = 12.5.sp, lineHeight = 18.sp, color = palette.faint)
                    }
                }
            }

            // Tip text matching M2 / M8
            item {
                Text(
                    text = stringResource(R.string.home_tip),
                    fontSize = 12.sp,
                    color = palette.faint,
                    textAlign = TextAlign.Center,
                    modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 4.dp),
                )
            }
        }
    }

    // === M3 · GỬI & CHIA SẺ MÃ + QR ===
    @Composable
    private fun SendQrScreen(session: Session, onBack: () -> Unit) {
        val context = LocalContext.current
        val palette = LocalCrocPalette.current
        val activeDot = when (session.phase) {
            Phase.DONE -> palette.leaf
            Phase.FAILED -> palette.danger
            Phase.CANCELLED -> palette.faint
            else -> palette.amber
        }
        Column(
            modifier = Modifier
                .fillMaxSize()
                .background(palette.canvas)
                .statusBarsPadding()
                .navigationBarsPadding()
                .padding(horizontal = 16.dp, vertical = 14.dp),
            verticalArrangement = Arrangement.SpaceBetween,
        ) {
            Column(
                modifier = Modifier.weight(1f).verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(14.dp),
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                        modifier = Modifier.clip(RoundedCornerShape(8.dp)).clickable(onClick = onBack).padding(vertical = 4.dp, horizontal = 2.dp),
                    ) {
                        Icon(CrocIcons.ArrowLeft, contentDescription = null, tint = palette.ink, modifier = Modifier.size(18.dp))
                        Text(stringResource(R.string.back), fontSize = 14.sp, fontWeight = FontWeight.Medium, color = palette.ink)
                    }
                    StatusPill(
                        label = stringResource(phaseLabel(session.phase)),
                        dotColor = activeDot,
                        bg = if (session.phase == Phase.DONE) palette.leafSoft else palette.amberSoft,
                        fg = if (session.phase == Phase.DONE) palette.leaf else palette.amberText,
                        border = if (session.phase == Phase.DONE) palette.leafBorder else palette.amberBorder,
                    )
                }

                Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    Text(stringResource(R.string.share_qr_title), fontSize = 23.sp, fontWeight = FontWeight.Bold, color = palette.ink)
                    Text(
                        text = if (session.total > 0) stringResource(R.string.offer_summary, session.itemCount.coerceAtLeast(1), Formatter.formatFileSize(context, session.total)) else stringResource(phaseLabel(session.phase)),
                        fontSize = 12.5.sp,
                        color = palette.faint,
                    )
                }

                if (session.error != 0) {
                    Surface(color = palette.dangerSoft, shape = RoundedCornerShape(10.dp), border = BorderStroke(1.dp, palette.dangerBorder), modifier = Modifier.fillMaxWidth()) {
                        Text(stringResource(session.error, session.errorDetail), color = palette.danger, fontSize = 12.5.sp, modifier = Modifier.padding(12.dp))
                    }
                }

                if (session.code.isNotEmpty() && session.running) {
                    // Code slot with Amber Copy button
                    Surface(
                        color = palette.surface,
                        shape = RoundedCornerShape(12.dp),
                        border = BorderStroke(1.5.dp, palette.leafBorder),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Row(
                            modifier = Modifier.fillMaxWidth().padding(start = 14.dp, end = 6.dp, top = 6.dp, bottom = 6.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.SpaceBetween,
                        ) {
                            Text(
                                text = session.code,
                                fontFamily = FontFamily.Monospace,
                                fontWeight = FontWeight.Bold,
                                fontSize = 13.5.sp,
                                color = palette.leaf,
                                maxLines = 2,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.weight(1f).padding(end = 8.dp),
                            )
                            Button(
                                onClick = { copyCode(session.code) },
                                shape = RoundedCornerShape(8.dp),
                                contentPadding = PaddingValues(horizontal = 14.dp, vertical = 6.dp),
                                colors = ButtonDefaults.buttonColors(containerColor = palette.amber, contentColor = palette.amberInk),
                            ) { Text(stringResource(R.string.copy_short), fontSize = 12.5.sp, fontWeight = FontWeight.Bold) }
                        }
                    }

                    // Scannable QR Card
                    Surface(
                        color = palette.surface,
                        shape = RoundedCornerShape(16.dp),
                        border = BorderStroke(1.dp, palette.border),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Column(
                            modifier = Modifier.fillMaxWidth().padding(18.dp),
                            horizontalAlignment = Alignment.CenterHorizontally,
                            verticalArrangement = Arrangement.spacedBy(12.dp),
                        ) {
                            QrCodeCard(data = session.code, modifier = Modifier.size(188.dp))
                            Text(
                                text = stringResource(R.string.qr_hint),
                                fontSize = 11.5.sp,
                                color = palette.faint,
                                textAlign = TextAlign.Center,
                            )
                        }
                    }

                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Button(
                            onClick = { shareCode(session.code) },
                            modifier = Modifier.weight(1f).height(46.dp),
                            shape = RoundedCornerShape(10.dp),
                            colors = ButtonDefaults.buttonColors(containerColor = palette.amber, contentColor = palette.amberInk),
                        ) { Text(stringResource(R.string.share_code), fontWeight = FontWeight.Bold, fontSize = 13.sp) }
                        OutlinedButton(
                            onClick = { copyCode(Wire.shareMessage(session.code)) },
                            modifier = Modifier.weight(1f).height(46.dp),
                            shape = RoundedCornerShape(10.dp),
                            border = BorderStroke(1.dp, palette.borderStrong),
                        ) { Text(stringResource(R.string.copy_link), fontWeight = FontWeight.SemiBold, fontSize = 13.sp, color = palette.ink) }
                    }
                }

                if (session.total > 0 && session.phase == Phase.TRANSFERRING) {
                    SectionCard(borderColor = palette.leafBorder) {
                        LinearProgressIndicator(
                            progress = { (session.done.toFloat() / session.total).coerceIn(0f, 1f) },
                            modifier = Modifier.fillMaxWidth().height(8.dp).clip(RoundedCornerShape(999.dp)),
                            color = palette.leaf,
                            trackColor = palette.inset,
                            strokeCap = StrokeCap.Round,
                        )
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                            Text(
                                text = "${Formatter.formatFileSize(context, session.done)} / ${Formatter.formatFileSize(context, session.total)}",
                                fontFamily = FontFamily.Monospace,
                                fontSize = 12.sp,
                                color = palette.muted,
                            )
                            if (session.speedBytesPerSec > 0) {
                                Text(
                                    text = Formatter.formatShortFileSize(context, session.speedBytesPerSec) + "/s",
                                    fontFamily = FontFamily.Monospace,
                                    fontSize = 12.sp,
                                    fontWeight = FontWeight.Bold,
                                    color = palette.leaf,
                                )
                            }
                        }
                    }
                }
            }

            Spacer(Modifier.height(12.dp))
            if (session.running) {
                OutlinedButton(
                    onClick = { Transfers.cancel(context) },
                    enabled = session.phase != Phase.FINISHING,
                    modifier = Modifier.fillMaxWidth().height(48.dp),
                    shape = RoundedCornerShape(12.dp),
                    border = BorderStroke(1.dp, palette.dangerBorder),
                    colors = ButtonDefaults.outlinedButtonColors(containerColor = palette.dangerSoft, contentColor = palette.danger),
                ) { Text(stringResource(R.string.cancel_session), fontWeight = FontWeight.Bold) }
            } else {
                Button(
                    onClick = { Transfers.reset() },
                    modifier = Modifier.fillMaxWidth().height(48.dp),
                    shape = RoundedCornerShape(12.dp),
                    colors = ButtonDefaults.buttonColors(containerColor = palette.amber, contentColor = palette.amberInk),
                ) { Text(stringResource(R.string.new_session), fontWeight = FontWeight.Bold) }
            }
        }
    }

    // === M4 · QUÉT QR & NHẬP MÃ NHẬN ===
    @Composable
    private fun ReceiveScreen(
        runtime: RuntimeStore,
        onBack: () -> Unit,
        onConnect: (String) -> Unit,
    ) {
        val context = LocalContext.current
        val palette = LocalCrocPalette.current
        var code by rememberSaveable { mutableStateOf("") }
        var scanNote by remember { mutableIntStateOf(0) }
        var subfolder by remember { mutableStateOf(runtime.receiveSubfolder) }
        var editingFolder by remember { mutableStateOf(false) }

        Column(
            modifier = Modifier
                .fillMaxSize()
                .background(palette.canvas)
                .statusBarsPadding()
                .navigationBarsPadding()
                .padding(horizontal = 16.dp, vertical = 14.dp),
            verticalArrangement = Arrangement.SpaceBetween,
        ) {
            Column(
                modifier = Modifier.weight(1f).verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(14.dp),
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                        modifier = Modifier.clip(RoundedCornerShape(8.dp)).clickable(onClick = onBack).padding(vertical = 4.dp),
                    ) {
                        Icon(CrocIcons.ArrowLeft, contentDescription = null, tint = palette.ink, modifier = Modifier.size(18.dp))
                        Text(stringResource(R.string.receive_title), fontSize = 15.sp, fontWeight = FontWeight.Bold, color = palette.ink)
                    }
                }

                ScannerCard(hint = stringResource(R.string.qr_viewfinder_hint), message = if (scanNote == 0) "" else stringResource(scanNote)) { raw ->
                    when (val found = Scanned.parse(raw)) {
                        is Scanned.Code -> onConnect(found.code)
                        is Scanned.Pairing -> scanNote = R.string.scan_is_pairing
                        null -> scanNote = R.string.scan_unknown
                    }
                }

                // Code input + Folder card
                SectionCard {
                    Text(stringResource(R.string.receive_or_code), fontSize = 14.sp, fontWeight = FontWeight.Bold, color = palette.ink)
                    OutlinedTextField(
                        value = code,
                        keyboardOptions = CodeKeyboard,
                        onValueChange = { code = it.take(200) },
                        modifier = Modifier.fillMaxWidth(),
                        singleLine = true,
                        shape = RoundedCornerShape(10.dp),
                        textStyle = TextStyle(fontFamily = FontFamily.Monospace, fontSize = 13.sp, color = palette.ink),
                        placeholder = { Text(stringResource(R.string.code_hint), fontSize = 12.sp) },
                        trailingIcon = {
                            Surface(
                                color = palette.hover,
                                shape = RoundedCornerShape(6.dp),
                                modifier = Modifier.padding(end = 6.dp).clip(RoundedCornerShape(6.dp)).clickable {
                                    pasteFromClipboard()?.let { text -> code = (Scanned.parse(text) as? Scanned.Code)?.code ?: text.take(200) }
                                },
                            ) {
                                Text(stringResource(R.string.paste_code), color = palette.ink, fontSize = 12.sp, fontWeight = FontWeight.SemiBold, modifier = Modifier.padding(horizontal = 10.dp, vertical = 5.dp))
                            }
                        },
                        colors = OutlinedTextFieldDefaults.colors(
                            focusedContainerColor = palette.inset,
                            unfocusedContainerColor = palette.inset,
                            focusedBorderColor = palette.leaf,
                            unfocusedBorderColor = palette.borderStrong,
                        ),
                    )

                    // Save subfolder row
                    Surface(color = palette.inset, shape = RoundedCornerShape(10.dp), border = BorderStroke(1.dp, palette.border), modifier = Modifier.fillMaxWidth()) {
                        Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                                Column(Modifier.weight(1f)) {
                                    Text(stringResource(R.string.save_subfolder), fontSize = 11.sp, color = palette.faint)
                                    Text(
                                        text = "Downloads/$subfolder · ${stringResource(if (runtime.collisionPolicy == COLLISION_REJECT) R.string.collision_reject else R.string.collision_rename)}",
                                        fontSize = 12.5.sp,
                                        fontWeight = FontWeight.SemiBold,
                                        color = palette.ink,
                                    )
                                }
                                Text(
                                    text = stringResource(R.string.edit),
                                    fontSize = 12.sp,
                                    fontWeight = FontWeight.Bold,
                                    color = palette.leaf,
                                    modifier = Modifier.clickable { editingFolder = !editingFolder },
                                )
                            }
                            if (editingFolder) {
                                OutlinedTextField(
                                    value = subfolder,
                                    onValueChange = { subfolder = it.take(40); runtime.receiveSubfolder = it },
                                    singleLine = true,
                                    modifier = Modifier.fillMaxWidth(),
                                    label = { Text(stringResource(R.string.save_subfolder)) },
                                )
                            }
                        }
                    }

                }
            }

            Spacer(Modifier.height(12.dp))
            Button(
                onClick = { onConnect(code) },
                enabled = code.isNotBlank(),
                modifier = Modifier.fillMaxWidth().height(50.dp),
                shape = RoundedCornerShape(12.dp),
                colors = ButtonDefaults.buttonColors(
                    containerColor = palette.amber,
                    contentColor = palette.amberInk,
                    disabledContainerColor = palette.hover,
                    disabledContentColor = palette.faint,
                ),
            ) { Text(stringResource(R.string.receive_connect_btn), fontWeight = FontWeight.Bold, fontSize = 14.sp) }
        }
    }

    // === M5 · OFFER BOTTOM SHEET ===
    @Composable
    private fun OfferBottomSheet(session: Session, runtime: RuntimeStore) {
        val context = LocalContext.current
        val palette = LocalCrocPalette.current
        val selectedPaths = remember(session.offer) {
            mutableStateListOf<String>().apply {
                addAll(session.offer.filterNot { it.directory }.map { it.path })
            }
        }
        val selectedBytes = session.offer.filter { !it.directory && it.path in selectedPaths }.sumOf { it.size }
        val dangerous = remember(session.offer, selectedPaths.size) {
            session.offer.filter { !it.directory && (!session.offerSelective || it.path in selectedPaths) && SafetyPolicy.isDangerousFileName(it.path) }
        }
        val freeBytes = remember { runCatching { StatFs(context.cacheDir.path).availableBytes }.getOrDefault(0L) }

        Box(Modifier.fillMaxSize().background(Color.Black.copy(alpha = 0.65f)), contentAlignment = Alignment.BottomCenter) {
            Surface(
                color = palette.surface,
                shape = RoundedCornerShape(topStart = 22.dp, topEnd = 22.dp),
                border = BorderStroke(1.dp, palette.borderStrong),
                modifier = Modifier.fillMaxWidth(),
            ) {
                Column(
                    modifier = Modifier.fillMaxWidth().navigationBarsPadding().padding(horizontal = 18.dp, vertical = 14.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    // Drag handle
                    Box(Modifier.align(Alignment.CenterHorizontally).width(40.dp).height(4.dp).clip(RoundedCornerShape(999.dp)).background(palette.borderStrong))

                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                        Text(
                            text = stringResource(R.string.offer_badge),
                            fontSize = 10.5.sp,
                            fontWeight = FontWeight.Bold,
                            fontFamily = FontFamily.Monospace,
                            color = palette.amberText,
                            modifier = Modifier.clip(RoundedCornerShape(999.dp)).background(palette.amberSoft).padding(horizontal = 10.dp, vertical = 4.dp),
                        )
                        StatusPill(label = "E2EE PAKE", dotColor = palette.leaf, bg = palette.leafSoft, fg = palette.leaf, border = palette.leafBorder)
                    }

                    Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                        if (session.peerName.isNotEmpty()) {
                            Text(stringResource(R.string.offer_from, session.peerName), fontSize = 13.sp, fontWeight = FontWeight.SemiBold, color = palette.leaf)
                        }
                        Text(
                            text = stringResource(R.string.offer_summary, session.offer.count { !it.directory }, Formatter.formatFileSize(context, session.total)),
                            fontSize = 19.sp,
                            fontWeight = FontWeight.Bold,
                            color = palette.ink,
                        )
                        Text(
                            text = "Downloads/${runtime.receiveSubfolder} · ${stringResource(R.string.free_space_fmt, Formatter.formatFileSize(context, freeBytes))}",
                            fontSize = 11.5.sp,
                            color = palette.faint,
                        )
                    }

                    if (session.offerSelective) {
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                            Row(horizontalArrangement = Arrangement.spacedBy(14.dp)) {
                                Text(
                                    text = stringResource(R.string.select_all),
                                    fontSize = 12.sp,
                                    fontWeight = FontWeight.Bold,
                                    color = palette.leaf,
                                    modifier = Modifier.clickable {
                                        selectedPaths.clear()
                                        selectedPaths.addAll(session.offer.filterNot { it.directory }.map { it.path })
                                    },
                                )
                                Text(
                                    text = stringResource(R.string.clear_selection),
                                    fontSize = 12.sp,
                                    color = palette.muted,
                                    modifier = Modifier.clickable { selectedPaths.clear() },
                                )
                            }
                            Text(
                                text = Formatter.formatFileSize(context, selectedBytes),
                                fontFamily = FontFamily.Monospace,
                                fontSize = 12.sp,
                                fontWeight = FontWeight.Bold,
                                color = palette.amberText,
                            )
                        }
                    }

                    Surface(
                        color = palette.inset,
                        shape = RoundedCornerShape(12.dp),
                        border = BorderStroke(1.dp, palette.border),
                        modifier = Modifier.fillMaxWidth().heightIn(max = 220.dp),
                    ) {
                        Column(Modifier.verticalScroll(rememberScrollState())) {
                            session.offer.take(200).forEachIndexed { idx, entry ->
                                if (idx > 0) HorizontalDivider(color = palette.border)
                                val checked = !session.offerSelective || entry.path in selectedPaths
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .clickable(enabled = session.offerSelective && !entry.directory) {
                                            if (entry.path in selectedPaths) selectedPaths.remove(entry.path) else selectedPaths.add(entry.path)
                                        }
                                        .padding(horizontal = 12.dp, vertical = 10.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                                ) {
                                    if (session.offerSelective && !entry.directory) {
                                        Box(
                                            contentAlignment = Alignment.Center,
                                            modifier = Modifier
                                                .size(20.dp)
                                                .clip(RoundedCornerShape(6.dp))
                                                .background(if (checked) palette.leaf else Color.Transparent)
                                                .border(1.5.dp, if (checked) palette.leaf else palette.borderStrong, RoundedCornerShape(6.dp)),
                                        ) {
                                            if (checked) Icon(CrocIcons.Check, contentDescription = null, tint = palette.surface, modifier = Modifier.size(14.dp))
                                        }
                                    } else {
                                        Icon(
                                            imageVector = if (entry.directory) CrocIcons.Folder else CrocIcons.File,
                                            contentDescription = null,
                                            tint = if (entry.directory) palette.leaf else palette.muted,
                                            modifier = Modifier.size(16.dp),
                                        )
                                    }
                                    Text(
                                        text = if (entry.directory) entry.path + "/" else entry.path,
                                        fontSize = 13.sp,
                                        color = if (checked) palette.ink else palette.faint,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                        modifier = Modifier.weight(1f),
                                    )
                                    if (!entry.directory) {
                                        Text(
                                            text = Formatter.formatFileSize(context, entry.size),
                                            fontFamily = FontFamily.Monospace,
                                            fontSize = 11.sp,
                                            color = palette.muted,
                                        )
                                    }
                                }
                            }
                        }
                    }

                    if (dangerous.isNotEmpty()) {
                        Surface(color = palette.dangerSoft, shape = RoundedCornerShape(10.dp), border = BorderStroke(1.dp, palette.dangerBorder), modifier = Modifier.fillMaxWidth()) {
                            Text(
                                text = stringResource(R.string.danger_warning, dangerous.take(3).joinToString(", ") { it.path.substringAfterLast('/') }),
                                color = palette.danger,
                                fontSize = 11.5.sp,
                                modifier = Modifier.padding(10.dp),
                            )
                        }
                    } else {
                        Surface(color = palette.inset, shape = RoundedCornerShape(10.dp), border = BorderStroke(1.dp, palette.border), modifier = Modifier.fillMaxWidth()) {
                            Text(stringResource(R.string.offer_safety), fontSize = 11.5.sp, color = palette.muted, modifier = Modifier.padding(10.dp))
                        }
                    }

                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        OutlinedButton(
                            onClick = { Transfers.decide(context, false) },
                            modifier = Modifier.weight(0.9f).height(48.dp),
                            shape = RoundedCornerShape(12.dp),
                            border = BorderStroke(1.dp, palette.dangerBorder),
                            colors = ButtonDefaults.outlinedButtonColors(containerColor = palette.dangerSoft, contentColor = palette.danger),
                        ) { Text(stringResource(R.string.reject), fontWeight = FontWeight.Bold) }
                        Button(
                            onClick = {
                                val chosen = if (session.offerSelective) selectedPaths.toSet() else null
                                Transfers.decide(context, true, chosen)
                            },
                            enabled = !session.offerSelective || selectedPaths.isNotEmpty(),
                            modifier = Modifier.weight(1.4f).height(48.dp),
                            shape = RoundedCornerShape(12.dp),
                            colors = ButtonDefaults.buttonColors(containerColor = palette.amber, contentColor = palette.amberInk),
                        ) {
                            val sizeLabel = Formatter.formatFileSize(context, if (session.offerSelective) selectedBytes else session.total)
                            Text("${stringResource(R.string.accept)} ($sizeLabel)", fontWeight = FontWeight.Bold, maxLines = 1)
                        }
                    }
                }
            }
        }
    }

    // === M6 · TRUYỀN NHẬN (Đang chạy | Hàng đợi | Lịch sử) ===
    @Composable
    private fun TransfersScreen(
        settings: Settings,
        runtime: RuntimeStore,
        queueStore: QueueStore,
        dataRevision: Int,
        onDataChanged: () -> Unit,
        modifier: Modifier,
    ) {
        val context = LocalContext.current
        val palette = LocalCrocPalette.current
        var subTab by rememberSaveable { mutableIntStateOf(0) } // 0=active, 1=queue, 2=history
        val session = Transfers.session
        val history = remember(dataRevision, session.phase) { settings.history() }
        val queue = remember(queueStore.revision) { queueStore.manager.list() }
        val format = remember { DateFormat.getDateTimeInstance(DateFormat.SHORT, DateFormat.SHORT) }
        val activeCount = if (session.phase != Phase.IDLE) 1 else 0

        LazyColumn(
            modifier = modifier,
            contentPadding = PaddingValues(top = 18.dp, bottom = 20.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            item {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(
                        text = stringResource(R.string.tab_transfers),
                        fontSize = 24.sp,
                        fontWeight = FontWeight.Bold,
                        color = palette.ink,
                        letterSpacing = (-0.5).sp,
                    )
                    if (history.isNotEmpty()) {
                        Text(
                            text = stringResource(R.string.clear_done),
                            fontSize = 12.5.sp,
                            fontWeight = FontWeight.Bold,
                            color = palette.leaf,
                            modifier = Modifier.clickable { settings.clearHistory(); onDataChanged() },
                        )
                    }
                }
            }

            // Segmented tabs: Đang chạy | Hàng đợi | Lịch sử
            item {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(10.dp))
                        .background(palette.surface)
                        .border(1.dp, palette.border, RoundedCornerShape(10.dp))
                        .padding(3.dp),
                    horizontalArrangement = Arrangement.spacedBy(3.dp),
                ) {
                    listOf(
                        stringResource(R.string.tab_active, if (session.running) 1 else 0),
                        stringResource(R.string.tab_queue, queue.size),
                        stringResource(R.string.tab_history),
                    ).forEachIndexed { idx, label ->
                        val active = subTab == idx
                        Box(
                            contentAlignment = Alignment.Center,
                            modifier = Modifier
                                .weight(1f)
                                .height(34.dp)
                                .clip(RoundedCornerShape(8.dp))
                                .background(if (active) palette.leaf else Color.Transparent)
                                .clickable { subTab = idx },
                        ) {
                            Text(
                                text = label,
                                fontSize = 11.5.sp,
                                fontWeight = if (active) FontWeight.Bold else FontWeight.Medium,
                                color = if (active) palette.surface else palette.muted,
                                maxLines = 1,
                            )
                        }
                    }
                }
            }

            if (subTab == 0) {
                if (activeCount == 0) {
                    item {
                        SectionCard { Text(stringResource(R.string.no_active_transfers), fontSize = 13.sp, color = palette.faint) }
                    }
                } else {
                    item {
                        ActiveTransferCard(session = session)
                    }
                }
            }

            if (subTab == 1) {
                item {
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                        Text(stringResource(R.string.queue_title).uppercase(), fontSize = 10.5.sp, fontWeight = FontWeight.Bold, letterSpacing = 0.6.sp, color = palette.faint)
                        if (queue.isNotEmpty()) {
                            Text(
                                text = stringResource(R.string.queue_prune),
                                fontSize = 12.sp,
                                fontWeight = FontWeight.Bold,
                                color = palette.leaf,
                                modifier = Modifier.clickable { QueueRunner.prune(context) },
                            )
                        }
                    }
                }

                if (queue.isEmpty()) {
                    item { SectionCard { Text(stringResource(R.string.queue_empty), fontSize = 13.sp, color = palette.faint) } }
                } else {
                    items(queue, key = { it.id }) { item -> QueueCard(item, queueStore) }
                }
            }

            if (subTab == 2) {
                item { StatsCard() }
                item {
                    Text(
                        text = stringResource(R.string.retention_days, runtime.historyRetentionDays),
                        fontSize = 11.5.sp,
                        color = palette.faint,
                    )
                }
                if (history.isEmpty()) {
                    item { SectionCard { Text(stringResource(R.string.history_empty), fontSize = 13.sp, color = palette.faint) } }
                } else {
                    items(history) { item ->
                        val direction = stringResource(if (item.sent) R.string.history_sent else R.string.history_received)
                        val phase = runCatching { Phase.valueOf(item.phase) }.getOrDefault(Phase.FAILED)
                        val ok = phase == Phase.DONE
                        val failed = phase == Phase.FAILED
                        Surface(color = palette.surface, shape = RoundedCornerShape(14.dp), border = BorderStroke(1.dp, palette.border), modifier = Modifier.fillMaxWidth()) {
                            Row(
                                modifier = Modifier.fillMaxWidth().padding(14.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(12.dp),
                            ) {
                                IconBadge(
                                    icon = if (item.sent) CrocIcons.Upload else CrocIcons.Download,
                                    bg = if (item.sent) palette.amberSoft else palette.leafSoft,
                                    tint = if (item.sent) palette.amberText else palette.leaf,
                                    border = if (item.sent) palette.amberBorder else palette.leafBorder,
                                )
                                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                                    Text(direction, fontSize = 14.sp, fontWeight = FontWeight.SemiBold, color = palette.ink)
                                    Text(format.format(Date(item.at)), fontFamily = FontFamily.Monospace, fontSize = 11.sp, color = palette.faint)
                                }
                                StatusPill(
                                    label = stringResource(phaseLabel(phase)),
                                    dotColor = if (ok) palette.leaf else if (failed) palette.danger else palette.faint,
                                    bg = if (ok) palette.leafSoft else if (failed) palette.dangerSoft else palette.hover,
                                    fg = if (ok) palette.leaf else if (failed) palette.danger else palette.muted,
                                )
                            }
                        }
                    }
                }
            }
        }
    }

    @Composable
    private fun QueueCard(item: QueueEntry, store: QueueStore) {
        val context = LocalContext.current
        val palette = LocalCrocPalette.current
        SectionCard(contentPadding = PaddingValues(start = 14.dp, end = 14.dp, top = 14.dp, bottom = 4.dp)) {
            Column(verticalArrangement = Arrangement.spacedBy(3.dp)) {
                Text(item.label, fontSize = 14.sp, fontWeight = FontWeight.Bold, color = palette.ink, maxLines = 1, overflow = TextOverflow.Ellipsis)
                Text(
                    text = queueStatus(item),
                    fontSize = 12.5.sp,
                    lineHeight = 18.sp,
                    color = if (item.state == "failed") palette.danger else palette.faint,
                )
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    if (item.state in setOf("pending", "paused", "failed")) {
                        if (item.recipientId.isEmpty()) {
                            TextAction(stringResource(R.string.start_send), palette.amberText) {
                                showCode = true
                                QueueRunner.sendWithCode(context, item.id)
                            }
                        } else {
                            TextAction(stringResource(if (item.state == "paused") R.string.queue_resume else R.string.queue_retry), palette.amberText) {
                                store.manager.action(item.id, "retry_now")
                                RingManager.kick()
                            }
                            if (item.state == "pending") {
                                TextAction(stringResource(R.string.queue_pause), palette.muted) { store.manager.action(item.id, "pause") }
                            }
                        }
                    }
                    TextAction(stringResource(if (item.state == "sending") R.string.cancel else R.string.remove), palette.danger) {
                        QueueRunner.delete(context, item.id)
                    }
                }
            }
        }
    }

    @Composable
    private fun queueStatus(item: QueueEntry): String {
        val name = item.recipientName
        val state = when (item.state) {
            "sending" -> stringResource(R.string.queue_sending)
            "completed" -> stringResource(R.string.phase_done)
            "paused" -> stringResource(R.string.queue_paused)
            "expired" -> stringResource(R.string.queue_expired)
            "cancelled" -> stringResource(R.string.phase_cancelled)
            "failed" -> stringResource(peerErrorText(item.error))
            else -> if (name.isEmpty()) stringResource(R.string.queue_needs_code) else stringResource(R.string.queue_waits)
        }
        return if (name.isEmpty()) state else "$name · $state"
    }

    @Composable
    private fun ActiveTransferCard(session: Session) {
        val context = LocalContext.current
        val palette = LocalCrocPalette.current
        val isSend = session.sending
        val pct = if (session.total > 0) (session.done.toFloat() / session.total).coerceIn(0f, 1f) else 0f
        SectionCard(borderColor = if (session.running) palette.leafBorder else palette.border) {
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f).padding(end = 10.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    Text(stringResource(phaseLabel(session.phase)), fontSize = 14.5.sp, fontWeight = FontWeight.Bold, color = palette.ink)
                    val direction = stringResource(if (isSend) R.string.send else R.string.receive)
                    Text(
                        text = if (session.peerName.isEmpty()) direction else "$direction · ${session.peerName}",
                        fontSize = 12.5.sp,
                        color = palette.faint,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                StatusPill(
                    label = if (session.lan) "LAN" else "Relay",
                    dotColor = if (session.lan) palette.leaf else palette.info,
                    bg = if (session.lan) palette.leafSoft else palette.infoSoft,
                    fg = if (session.lan) palette.leaf else palette.info,
                    border = if (session.lan) palette.leafBorder else palette.info,
                )
            }
            if (session.error != 0) {
                Text(stringResource(session.error, session.errorDetail), fontSize = 12.sp, color = palette.danger)
            }
            if (session.total > 0) {
                LinearProgressIndicator(
                    progress = { pct },
                    modifier = Modifier.fillMaxWidth().height(8.dp).clip(RoundedCornerShape(999.dp)),
                    color = if (isSend) palette.amber else palette.leaf,
                    trackColor = palette.inset,
                    strokeCap = StrokeCap.Round,
                )
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                    Text(
                        text = "${Formatter.formatFileSize(context, session.done)} / ${Formatter.formatFileSize(context, session.total)} (${(pct * 100).toInt()}%)",
                        fontFamily = FontFamily.Monospace,
                        fontSize = 11.5.sp,
                        color = palette.muted,
                    )
                    if (session.speedBytesPerSec > 0) {
                        Text(
                            text = Formatter.formatShortFileSize(context, session.speedBytesPerSec) + "/s",
                            fontFamily = FontFamily.Monospace,
                            fontSize = 11.5.sp,
                            fontWeight = FontWeight.Bold,
                            color = if (isSend) palette.amberText else palette.leaf,
                        )
                    }
                }
            }
            if (session.savedTo.isNotEmpty()) {
                Text(stringResource(R.string.saved_to, session.savedTo), fontFamily = FontFamily.Monospace, fontSize = 11.5.sp, color = palette.leaf)
            }
            if (session.dangerousFiles.isNotEmpty()) {
                Surface(color = palette.dangerSoft, shape = RoundedCornerShape(10.dp), border = BorderStroke(1.dp, palette.dangerBorder), modifier = Modifier.fillMaxWidth()) {
                    Text(stringResource(R.string.danger_warning, session.dangerousFiles.joinToString(", ")), fontSize = 11.5.sp, color = palette.danger, modifier = Modifier.padding(10.dp))
                }
            }
            if (session.running && isSend && session.peerId.isEmpty()) {
                SecondaryButton(stringResource(R.string.show_code), Modifier.fillMaxWidth()) { showCode = true }
            }
            if (session.running) {
                OutlinedButton(
                    onClick = { Transfers.cancel(context) },
                    enabled = session.phase != Phase.FINISHING,
                    modifier = Modifier.fillMaxWidth().height(42.dp),
                    shape = RoundedCornerShape(10.dp),
                    border = BorderStroke(1.dp, palette.dangerBorder),
                    colors = ButtonDefaults.outlinedButtonColors(containerColor = palette.dangerSoft, contentColor = palette.danger),
                ) { Text(stringResource(R.string.cancel_session), fontWeight = FontWeight.Bold, fontSize = 13.sp) }
            } else {
                Button(
                    onClick = { Transfers.reset() },
                    modifier = Modifier.fillMaxWidth().height(42.dp),
                    shape = RoundedCornerShape(10.dp),
                    colors = ButtonDefaults.buttonColors(containerColor = palette.amber, contentColor = palette.amberInk),
                ) { Text(stringResource(R.string.new_session), fontWeight = FontWeight.Bold, fontSize = 13.sp) }
            }
        }
    }

    // === M7 · CÀI ĐẶT ===
    @Composable
    private fun SettingsScreen(
        settings: Settings,
        runtime: RuntimeStore,
        identityStore: IdentityStore,
        theme: String,
        onTheme: (String) -> Unit,
        modifier: Modifier,
    ) {
        val context = LocalContext.current
        val palette = LocalCrocPalette.current
        var deviceName by remember { mutableStateOf(identityStore.manager.displayName) }
        var visibility by remember { mutableStateOf(identityStore.manager.visibility) }
        var powerMode by remember { mutableStateOf(runtime.powerMode) }
        var collision by remember { mutableStateOf(runtime.collisionPolicy) }
        var routeMode by remember { mutableStateOf(runtime.routeMode) }
        var wifiOnly by remember { mutableStateOf(!runtime.allowMobileData) }
        var lanEnabled by remember { mutableStateOf(runtime.autoDiscovery) }
        var lanDirect by remember { mutableStateOf(runtime.lanDirect) }
        var smartZip by remember { mutableStateOf(runtime.smartZip) }
        var ready by remember { mutableStateOf(runtime.backgroundReady) }
        var quiet by remember { mutableStateOf(runtime.quietHours) }
        var quietFrom by remember { mutableStateOf(runtime.quietFrom) }
        var quietTo by remember { mutableStateOf(runtime.quietTo) }
        var organize by remember { mutableStateOf(runtime.organizeMode) }
        val appVersion = remember { packageManager.getPackageInfo(packageName, 0).versionName.orEmpty() }
        var subfolder by remember { mutableStateOf(runtime.receiveSubfolder) }
        var notifyIn by remember { mutableStateOf(runtime.notifyIncoming) }
        var notifyDone by remember { mutableStateOf(runtime.notifyCompleted) }
        var notifyFail by remember { mutableStateOf(runtime.notifyFailed) }
        var notifyCancel by remember { mutableStateOf(runtime.notifyCancelled) }

        var expandIdentity by remember { mutableStateOf(false) }
        var expandSecurity by remember { mutableStateOf(false) }
        var expandNotif by remember { mutableStateOf(false) }
        var expandStorage by remember { mutableStateOf(false) }

        var address by rememberSaveable { mutableStateOf(settings.relayAddress) }
        var password by remember { mutableStateOf(settings.relayPassword) }
        var relayMsg by remember { mutableIntStateOf(0) }
        var pinInput by remember { mutableStateOf("") }
        var pinStatus by remember { mutableStateOf(false) }
        var confirmRotate by remember { mutableStateOf(false) }
        val peers = rememberPeers()

        var updateInfo by remember { mutableStateOf<ReleaseInfo?>(null) }
        var updateText by remember { mutableStateOf("") }
        var checkingUpdate by remember { mutableStateOf(false) }
        var confirmDownload by remember { mutableStateOf(false) }

        val shortId = "CC-" + identityStore.manager.deviceId.take(4).uppercase(Locale.ROOT)
        val visLabel = stringResource(
            when (visibility) {
                VISIBILITY_TRUSTED -> R.string.vis_trusted
                VISIBILITY_HIDDEN -> R.string.vis_hidden
                else -> R.string.vis_everyone
            },
        )
        val currentLocaleName = if (Locale.getDefault().language == "vi") "Tiếng Việt" else "English"

        if (confirmRotate) {
            AlertDialog(
                onDismissRequest = { confirmRotate = false },
                containerColor = palette.surface,
                title = { Text(stringResource(R.string.rotate_key), color = palette.ink, fontWeight = FontWeight.Bold) },
                text = { Text(stringResource(R.string.rotate_body), color = palette.muted, fontSize = 14.sp) },
                confirmButton = {
                    TextAction(stringResource(R.string.rotate_key), palette.danger) {
                        identityStore.manager.rotateIdentity()
                        RingManager.peersChanged()
                        confirmRotate = false
                    }
                },
                dismissButton = { TextAction(stringResource(R.string.cancel), palette.muted) { confirmRotate = false } },
            )
        }

        if (confirmDownload && updateInfo != null) {
            AlertDialog(
                onDismissRequest = { confirmDownload = false },
                containerColor = palette.surface,
                title = { Text(stringResource(R.string.confirm_download_title), color = palette.ink, fontWeight = FontWeight.Bold) },
                text = { Text(stringResource(R.string.confirm_download_body), color = palette.muted, fontSize = 13.sp) },
                confirmButton = {
                    Button(
                        onClick = {
                            confirmDownload = false
                            val url = updateInfo?.downloadUrl?.takeIf { it.startsWith("https://github.com/KidouNguyen25/CrocCoc/releases/") }
                                ?: "https://github.com/KidouNguyen25/CrocCoc/releases"
                            runCatching { startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(url))) }
                        },
                        colors = ButtonDefaults.buttonColors(containerColor = palette.amber, contentColor = palette.amberInk),
                    ) { Text(stringResource(R.string.open_release), fontWeight = FontWeight.Bold) }
                },
                dismissButton = {
                    TextButton(onClick = { confirmDownload = false }) { Text(stringResource(R.string.cancel), color = palette.muted) }
                },
            )
        }

        LazyColumn(
            modifier = modifier,
            contentPadding = PaddingValues(top = 18.dp, bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            item {
                Text(stringResource(R.string.tab_settings), fontSize = 24.sp, fontWeight = FontWeight.Bold, color = palette.ink, letterSpacing = (-0.5).sp)
            }

            // Profile / Identity Card (leaf border)
            item {
                SectionCard(borderColor = palette.leafBorder) {
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                            Text(deviceName, fontSize = 15.5.sp, fontWeight = FontWeight.Bold, color = palette.ink)
                            Text("ID: $shortId · $visLabel", fontFamily = FontFamily.Monospace, fontSize = 11.5.sp, color = palette.faint)
                        }
                        Surface(
                            color = palette.leafSoft,
                            shape = RoundedCornerShape(8.dp),
                            border = BorderStroke(1.dp, palette.leafBorder),
                            modifier = Modifier.clip(RoundedCornerShape(8.dp)).clickable { expandIdentity = !expandIdentity },
                        ) {
                            Text(stringResource(R.string.edit), fontSize = 12.sp, fontWeight = FontWeight.Bold, color = palette.leaf, modifier = Modifier.padding(horizontal = 12.dp, vertical = 6.dp))
                        }
                    }

                    if (expandIdentity) {
                        HorizontalDivider(color = palette.border)
                        OutlinedTextField(
                            value = deviceName,
                            onValueChange = { deviceName = it.take(48) },
                            modifier = Modifier.fillMaxWidth(),
                            singleLine = true,
                            label = { Text(stringResource(R.string.device_name), fontSize = 12.sp) },
                        )
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                            listOf(VISIBILITY_EVERYONE to R.string.vis_everyone, VISIBILITY_TRUSTED to R.string.vis_trusted, VISIBILITY_HIDDEN to R.string.vis_hidden).forEach { (mode, res) ->
                                val active = visibility == mode
                                Box(
                                    contentAlignment = Alignment.Center,
                                    modifier = Modifier.weight(1f).height(34.dp).clip(RoundedCornerShape(8.dp))
                                        .background(if (active) palette.leafSoft else palette.inset)
                                        .border(1.dp, if (active) palette.leafBorder else palette.border, RoundedCornerShape(8.dp))
                                        .clickable {
                                            visibility = mode
                                            identityStore.manager.updateVisibility(mode)
                                            RingManager.refresh(context)
                                        },
                                ) { Text(stringResource(res), fontSize = 11.5.sp, fontWeight = FontWeight.SemiBold, color = if (active) palette.leaf else palette.muted) }
                            }
                        }
                        Button(
                            onClick = {
                                runCatching { identityStore.manager.updateDisplayName(deviceName.ifBlank { identityStore.manager.defaultName }) }
                                deviceName = identityStore.manager.displayName
                                expandIdentity = false
                            },
                            modifier = Modifier.fillMaxWidth().height(42.dp),
                            shape = RoundedCornerShape(10.dp),
                            colors = ButtonDefaults.buttonColors(containerColor = palette.amber, contentColor = palette.amberInk),
                        ) { Text(stringResource(R.string.save), fontWeight = FontWeight.Bold) }
                    }
                }
            }

            // Paired devices
            item {
                SectionCard {
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                        SectionTitle(stringResource(R.string.paired_devices, peers.size))
                        TextAction(stringResource(R.string.pair_device), palette.leaf) { overlay = Overlay.Pair }
                    }
                    if (peers.isEmpty()) Text(stringResource(R.string.pair_hint), fontSize = 12.5.sp, lineHeight = 18.sp, color = palette.faint)
                    peers.forEach { peer ->
                        HorizontalDivider(color = palette.border)
                        SettingsNavRow("${peer.displayName} · ${deviceStatus(peer)}") { overlay = Overlay.Device(peer.deviceId) }
                    }
                }
            }

            // GIAO DIỆN & NGÔN NGỮ Card
            item {
                SectionCard {
                    Text(stringResource(R.string.settings_appearance).uppercase(), fontSize = 10.5.sp, fontWeight = FontWeight.Bold, letterSpacing = 0.6.sp, color = palette.faint)
                    Row(
                        modifier = Modifier.fillMaxWidth().clip(RoundedCornerShape(10.dp)).background(palette.inset).border(1.dp, palette.border, RoundedCornerShape(10.dp)).padding(3.dp),
                        horizontalArrangement = Arrangement.spacedBy(3.dp),
                    ) {
                        listOf("system" to R.string.theme_system, "light" to R.string.theme_light, "dark" to R.string.theme_dark).forEach { (value, label) ->
                            val active = value == theme
                            Box(
                                contentAlignment = Alignment.Center,
                                modifier = Modifier.weight(1f).height(36.dp).clip(RoundedCornerShape(8.dp))
                                    .background(if (active) palette.amber else Color.Transparent)
                                    .clickable { onTheme(value) },
                            ) {
                                Text(stringResource(label), fontSize = 12.sp, fontWeight = if (active) FontWeight.Bold else FontWeight.Medium, color = if (active) palette.amberInk else palette.muted, maxLines = 1)
                            }
                        }
                    }
                    // Older versions follow the language of the phone.
                    if (Build.VERSION.SDK_INT >= 33) Row(
                        modifier = Modifier.fillMaxWidth().clickable {
                            if (Build.VERSION.SDK_INT >= 33) {
                                val nextTag = if (Locale.getDefault().language == "vi") "en" else "vi"
                                getSystemService(LocaleManager::class.java)?.applicationLocales = LocaleList.forLanguageTags(nextTag)
                            }
                        }.padding(vertical = 4.dp),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text(stringResource(R.string.settings_language), fontSize = 13.5.sp, fontWeight = FontWeight.Medium, color = palette.ink)
                        Text("$currentLocaleName ›", fontSize = 13.sp, fontWeight = FontWeight.SemiBold, color = palette.leaf)
                    }
                }
            }

            // HIỆU NĂNG, MẠNG & LƯU TRỮ Card
            item {
                SectionCard {
                    Text(stringResource(R.string.settings_perf_net).uppercase(), fontSize = 10.5.sp, fontWeight = FontWeight.Bold, letterSpacing = 0.6.sp, color = palette.faint)
                    Row(
                        modifier = Modifier.fillMaxWidth().clip(RoundedCornerShape(10.dp)).background(palette.inset).border(1.dp, palette.border, RoundedCornerShape(10.dp)).padding(3.dp),
                        horizontalArrangement = Arrangement.spacedBy(3.dp),
                    ) {
                        listOf(POWER_MAXIMUM to R.string.power_max, POWER_BALANCED to R.string.power_balanced, POWER_BATTERY_SAVER to R.string.power_saver).forEach { (mode, res) ->
                            val active = powerMode == mode
                            Box(
                                contentAlignment = Alignment.Center,
                                modifier = Modifier.weight(1f).height(34.dp).clip(RoundedCornerShape(8.dp))
                                    .background(if (active) palette.leaf else Color.Transparent)
                                    .clickable { powerMode = mode; runtime.powerMode = mode },
                            ) {
                                Text(stringResource(res), fontSize = 11.5.sp, fontWeight = if (active) FontWeight.Bold else FontWeight.Medium, color = if (active) palette.surface else palette.muted, maxLines = 1)
                            }
                        }
                    }

                    CrocToggleRow(
                        label = stringResource(R.string.wifi_only),
                        checked = wifiOnly,
                        onChange = { wifiOnly = it; runtime.allowMobileData = !it },
                    )
                    CrocToggleRow(stringResource(R.string.lan_direct), lanDirect) { lanDirect = it; runtime.lanDirect = it }
                    CrocToggleRow(stringResource(R.string.smart_zip), smartZip) { smartZip = it; runtime.smartZip = it }
                    HorizontalDivider(color = palette.border)
                    SettingsNavRow(stringResource(R.string.settings_relay_security)) { expandSecurity = !expandSecurity }
                    HorizontalDivider(color = palette.border)
                    SettingsNavRow(stringResource(R.string.settings_notif_tile)) { expandNotif = !expandNotif }
                    HorizontalDivider(color = palette.border)
                    SettingsNavRow(stringResource(R.string.settings_storage)) { expandStorage = !expandStorage }
                }
            }

            // Drill-down: Relay, Security, PIN, Close Friends, Pairing QR & Backup
            if (expandSecurity) {
                item {
                    SectionCard {
                        Text(stringResource(R.string.settings_relay).uppercase(), fontSize = 10.5.sp, fontWeight = FontWeight.Bold, letterSpacing = 0.6.sp, color = palette.faint)
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                            listOf(ROUTE_AUTO to R.string.route_auto, ROUTE_P2P_ONLY to R.string.route_p2p_only).forEach { (mode, res) ->
                                val active = routeMode == mode
                                Box(
                                    contentAlignment = Alignment.Center,
                                    modifier = Modifier.weight(1f).height(34.dp).clip(RoundedCornerShape(8.dp))
                                        .background(if (active) palette.leafSoft else palette.inset)
                                        .border(1.dp, if (active) palette.leafBorder else palette.border, RoundedCornerShape(8.dp))
                                        .clickable { routeMode = mode; runtime.routeMode = mode },
                                ) { Text(stringResource(res), fontSize = 11.5.sp, fontWeight = FontWeight.SemiBold, color = if (active) palette.leaf else palette.muted) }
                            }
                        }
                        OutlinedTextField(value = address, onValueChange = { address = it.trim() }, keyboardOptions = CodeKeyboard, modifier = Modifier.fillMaxWidth(), singleLine = true, label = { Text(stringResource(R.string.relay_address), fontSize = 12.sp) })
                        OutlinedTextField(value = password, onValueChange = { password = it }, keyboardOptions = PasswordKeyboard, modifier = Modifier.fillMaxWidth(), singleLine = true, visualTransformation = PasswordVisualTransformation(), label = { Text(stringResource(R.string.relay_password), fontSize = 12.sp) })
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            Button(
                                onClick = { relayMsg = if (settings.saveRelay(address, password)) R.string.relay_saved else R.string.relay_invalid },
                                modifier = Modifier.weight(1f),
                                colors = ButtonDefaults.buttonColors(containerColor = palette.amber, contentColor = palette.amberInk),
                            ) { Text(stringResource(R.string.relay_save), fontWeight = FontWeight.Bold, fontSize = 12.sp) }
                            OutlinedButton(onClick = { settings.resetRelay(); address = settings.relayAddress; password = settings.relayPassword; relayMsg = R.string.relay_saved }, modifier = Modifier.weight(1f)) {
                                Text(stringResource(R.string.relay_reset), fontSize = 11.sp, maxLines = 1)
                            }
                        }
                        if (relayMsg != 0) Text(stringResource(relayMsg), fontSize = 12.sp, color = if (relayMsg == R.string.relay_saved) palette.leaf else palette.danger)

                        HorizontalDivider(color = palette.border)
                        Text(stringResource(R.string.pin_lock_title).uppercase(), fontSize = 10.5.sp, fontWeight = FontWeight.Bold, letterSpacing = 0.6.sp, color = palette.faint)
                        OutlinedTextField(value = pinInput, keyboardOptions = PinKeyboard, onValueChange = { pinInput = it.filter(Char::isDigit).take(8); pinStatus = false }, modifier = Modifier.fillMaxWidth(), singleLine = true, visualTransformation = PasswordVisualTransformation(), label = { Text(stringResource(R.string.pin_hint), fontSize = 12.sp) })
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            Button(onClick = { if (runtime.setPin(pinInput)) { pinInput = ""; pinStatus = true } }, modifier = Modifier.weight(1f), colors = ButtonDefaults.buttonColors(containerColor = palette.amber, contentColor = palette.amberInk)) { Text(stringResource(R.string.pin_save), fontSize = 12.sp, fontWeight = FontWeight.Bold) }
                            OutlinedButton(onClick = { runtime.clearPin(); pinStatus = true }, modifier = Modifier.weight(1f)) { Text(stringResource(R.string.pin_clear), fontSize = 12.sp) }
                        }
                        if (pinStatus) Text(stringResource(R.string.pin_saved), fontSize = 12.sp, color = palette.leaf)

                        HorizontalDivider(color = palette.border)
                        SectionTitle(stringResource(R.string.backup_title))
                        Text(stringResource(R.string.backup_hint), fontSize = 12.5.sp, lineHeight = 18.sp, color = palette.faint)
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            SecondaryButton(stringResource(R.string.export_settings), Modifier.weight(1f)) {
                                copyCode(identityStore.manager.exportBundleJson())
                                context.toast(R.string.backup_copied)
                            }
                            SecondaryButton(stringResource(R.string.import_settings), Modifier.weight(1f)) {
                                val count = runCatching { identityStore.manager.importBundleJson(pasteFromClipboard().orEmpty()) }.getOrNull()
                                RingManager.peersChanged()
                                if (count == null) context.toast(R.string.backup_bad) else context.toast(R.string.backup_done, count)
                            }
                        }
                        SecondaryButton(stringResource(R.string.rotate_key), Modifier.fillMaxWidth(), danger = true) { confirmRotate = true }
                    }
                }
            }

            // Drill-down: Notifications, LAN & Quick Settings Tile
            if (expandNotif) {
                item {
                    SectionCard {
                        CrocToggleRow(
                            label = stringResource(R.string.lan_toggle),
                            checked = lanEnabled,
                            onChange = { on ->
                                lanEnabled = on
                                runtime.autoDiscovery = on
                                RingManager.refresh(context)
                            },
                        )
                        CrocToggleRow(label = stringResource(R.string.ready_mode), checked = ready, enabled = lanEnabled) { on ->
                            ready = on
                            runtime.backgroundReady = on
                            TransferService.wake(context)
                        }
                        Text(stringResource(R.string.ready_mode_hint), fontSize = 12.5.sp, lineHeight = 18.sp, color = palette.faint)
                        HorizontalDivider(color = palette.border)
                        CrocToggleRow(label = stringResource(R.string.notif_incoming), checked = notifyIn, onChange = { notifyIn = it; runtime.notifyIncoming = it })
                        CrocToggleRow(label = stringResource(R.string.notif_completed), checked = notifyDone, onChange = { notifyDone = it; runtime.notifyCompleted = it })
                        CrocToggleRow(label = stringResource(R.string.notif_failed), checked = notifyFail, onChange = { notifyFail = it; runtime.notifyFailed = it })
                        CrocToggleRow(label = stringResource(R.string.notif_cancelled), checked = notifyCancel, onChange = { notifyCancel = it; runtime.notifyCancelled = it })
                        HorizontalDivider(color = palette.border)
                        CrocToggleRow(stringResource(R.string.quiet_hours), quiet) { quiet = it; runtime.quietHours = it }
                        if (quiet) {
                            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                SecondaryButton(stringResource(R.string.quiet_from, quietFrom), Modifier.weight(1f)) {
                                    pickTime(quietFrom) { quietFrom = it; runtime.quietFrom = it }
                                }
                                SecondaryButton(stringResource(R.string.quiet_to, quietTo), Modifier.weight(1f)) {
                                    pickTime(quietTo) { quietTo = it; runtime.quietTo = it }
                                }
                            }
                        }
                        Text(stringResource(R.string.quiet_hint), fontSize = 12.5.sp, lineHeight = 18.sp, color = palette.faint)
                    }
                }
            }

            // Drill-down: Storage & Collision
            if (expandStorage) {
                item {
                    SectionCard {
                        OutlinedTextField(
                            value = subfolder,
                            onValueChange = { subfolder = it.take(40); runtime.receiveSubfolder = it },
                            modifier = Modifier.fillMaxWidth(),
                            singleLine = true,
                            label = { Text(stringResource(R.string.save_subfolder), fontSize = 12.sp) },
                        )
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                            listOf(COLLISION_RENAME to R.string.collision_rename, COLLISION_REJECT to R.string.collision_reject).forEach { (mode, res) ->
                                val active = collision == mode
                                Box(
                                    contentAlignment = Alignment.Center,
                                    modifier = Modifier.weight(1f).height(34.dp).clip(RoundedCornerShape(8.dp))
                                        .background(if (active) palette.amber else palette.inset)
                                        .clickable { collision = mode; runtime.collisionPolicy = mode },
                                ) { Text(stringResource(res), fontSize = 12.sp, fontWeight = FontWeight.Bold, color = if (active) palette.surface else palette.muted) }
                            }
                        }
                        SectionTitle(stringResource(R.string.organize_title))
                        Segments(
                            listOf(
                                ORGANIZE_NONE to stringResource(R.string.organize_none),
                                ORGANIZE_DATE to stringResource(R.string.organize_date),
                                ORGANIZE_DEVICE to stringResource(R.string.organize_device),
                            ),
                            organize,
                        ) { organize = it; runtime.organizeMode = it }
                    }
                }
            }

            item { CheckCard() }

            // Amber-bordered Update Card matching M7
            item {
                SectionCard(borderColor = palette.amberBorder) {
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                        Column(Modifier.weight(1f).padding(end = 10.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                            Text(
                                text = if (updateInfo?.hasUpdate == true) stringResource(R.string.update_found, updateInfo!!.version) else stringResource(R.string.settings_updates) + " · v$appVersion",
                                fontSize = 13.5.sp,
                                fontWeight = FontWeight.Bold,
                                color = palette.amberText,
                            )
                            Text(
                                text = updateText.ifEmpty { stringResource(R.string.update_note) },
                                fontSize = 11.5.sp,
                                color = palette.muted,
                                lineHeight = 16.sp,
                            )
                        }
                        Button(
                            onClick = {
                                if (updateInfo?.hasUpdate == true) {
                                    confirmDownload = true
                                } else if (!checkingUpdate) {
                                    checkingUpdate = true
                                    kotlin.concurrent.thread {
                                        val info = UpdateChecker.checkLatest(appVersion)
                                        runOnUiThread {
                                            checkingUpdate = false
                                            updateInfo = info
                                            updateText = if (info?.hasUpdate == true) getString(R.string.update_found, info.version) else getString(R.string.up_to_date)
                                        }
                                    }
                                }
                            },
                            shape = RoundedCornerShape(10.dp),
                            contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
                            colors = ButtonDefaults.buttonColors(containerColor = palette.amber, contentColor = palette.amberInk),
                        ) {
                            Text(
                                text = stringResource(if (updateInfo?.hasUpdate == true) R.string.download_apk else R.string.check_updates),
                                fontSize = 12.sp,
                                fontWeight = FontWeight.Bold,
                                maxLines = 1,
                            )
                        }
                    }
                }
            }

            // About & Security Card
            item {
                SectionCard {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        IconBadge(CrocIcons.Shield, palette.leafSoft, palette.leaf, palette.leafBorder)
                        Column(Modifier.weight(1f)) {
                            Text(stringResource(R.string.settings_about), fontSize = 14.sp, fontWeight = FontWeight.SemiBold, color = palette.ink)
                            Text("CrocCoc v$appVersion · Apache-2.0", fontFamily = FontFamily.Monospace, fontSize = 11.sp, color = palette.faint)
                        }
                    }
                    Text(stringResource(R.string.settings_security_note), fontSize = 12.sp, color = palette.faint)
                }
            }
        }
    }

    private fun pickTime(current: String, onPick: (String) -> Unit) {
        val (hour, minute) = current.split(':').map { it.toInt() }
        TimePickerDialog(this, { _, h, m -> onPick("%02d:%02d".format(Locale.ROOT, h, m)) }, hour, minute, true).show()
    }

    private fun copyCode(code: String) = RingManager.copyText(this, code)

    private fun shareCode(code: String) = shareText(Wire.shareMessage(code))
}
