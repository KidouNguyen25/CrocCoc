package io.github.croccoc.app

import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

/** Codes and addresses are not words, so the keyboard must not correct or combine the letters. */
val CodeKeyboard = KeyboardOptions(autoCorrectEnabled = false, keyboardType = KeyboardType.Ascii)
val PinKeyboard = KeyboardOptions(autoCorrectEnabled = false, keyboardType = KeyboardType.NumberPassword)
val PasswordKeyboard = KeyboardOptions(autoCorrectEnabled = false, keyboardType = KeyboardType.Password)

@Composable
fun BrandMarkRow(sizeDp: Int, wordSizeSp: Int) {
    val palette = LocalCrocPalette.current
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(9.dp)) {
        Box(
            contentAlignment = Alignment.Center,
            modifier = Modifier
                .size(sizeDp.dp)
                .clip(RoundedCornerShape(9.dp))
                .background(palette.markBg)
                .border(1.dp, palette.markBorder, RoundedCornerShape(9.dp)),
        ) {
            Image(
                painter = painterResource(R.drawable.croccoc_mark),
                contentDescription = null,
                contentScale = ContentScale.Fit,
                modifier = Modifier.size((sizeDp - 8).dp),
            )
        }
        Text(
            text = buildAnnotatedString {
                withStyle(SpanStyle(color = palette.leaf, fontWeight = FontWeight.ExtraBold)) { append("Croc") }
                withStyle(SpanStyle(color = palette.flame, fontWeight = FontWeight.ExtraBold)) { append("Coc") }
            },
            fontSize = wordSizeSp.sp,
            letterSpacing = (-0.5).sp,
        )
    }
}

@Composable
fun StatusPill(label: String, dotColor: Color, bg: Color, fg: Color, border: Color? = null, modifier: Modifier = Modifier) {
    Row(
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp),
        modifier = modifier
            .clip(RoundedCornerShape(999.dp))
            .background(bg)
            .then(if (border != null) Modifier.border(1.dp, border, RoundedCornerShape(999.dp)) else Modifier)
            .padding(horizontal = 10.dp, vertical = 5.dp),
    ) {
        Box(Modifier.size(6.dp).clip(CircleShape).background(dotColor))
        Text(label, fontSize = 11.sp, fontWeight = FontWeight.SemiBold, color = fg, maxLines = 1)
    }
}

@Composable
fun SectionCard(
    borderColor: Color? = null,
    contentPadding: PaddingValues = PaddingValues(16.dp),
    content: @Composable () -> Unit,
) {
    val palette = LocalCrocPalette.current
    Surface(
        color = palette.surface,
        shape = RoundedCornerShape(16.dp),
        border = BorderStroke(1.dp, borderColor ?: palette.border),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Column(modifier = Modifier.padding(contentPadding), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            content()
        }
    }
}

@Composable
fun IconBadge(icon: ImageVector, bg: Color, tint: Color, border: Color) {
    Box(
        contentAlignment = Alignment.Center,
        modifier = Modifier.size(38.dp).clip(RoundedCornerShape(10.dp)).background(bg).border(1.dp, border, RoundedCornerShape(10.dp)),
    ) {
        Icon(icon, contentDescription = null, tint = tint, modifier = Modifier.size(18.dp))
    }
}

@Composable
fun CrocToggleRow(label: String, checked: Boolean, enabled: Boolean = true, onChange: (Boolean) -> Unit) {
    val palette = LocalCrocPalette.current
    Row(
        modifier = Modifier.fillMaxWidth().clickable(enabled = enabled) { onChange(!checked) }.padding(vertical = 4.dp),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(label, fontSize = 13.5.sp, color = if (enabled) palette.ink else palette.faint, modifier = Modifier.weight(1f).padding(end = 10.dp))
        Box(
            contentAlignment = if (checked) Alignment.CenterEnd else Alignment.CenterStart,
            modifier = Modifier
                .width(42.dp)
                .height(24.dp)
                .clip(RoundedCornerShape(999.dp))
                .background(if (checked) palette.leaf else palette.hover)
                .border(1.dp, if (checked) palette.leaf else palette.borderStrong, RoundedCornerShape(999.dp))
                .padding(3.dp),
        ) {
            Box(
                Modifier
                    .size(18.dp)
                    .clip(CircleShape)
                    .background(if (checked) palette.surface else palette.muted),
            )
        }
    }
}

@Composable
fun SettingsNavRow(label: String, onClick: () -> Unit) {
    val palette = LocalCrocPalette.current
    Row(
        modifier = Modifier.fillMaxWidth().clickable(onClick = onClick).padding(vertical = 6.dp),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(label, fontSize = 13.5.sp, fontWeight = FontWeight.Medium, color = palette.ink, modifier = Modifier.weight(1f))
        Icon(CrocIcons.ChevronRight, contentDescription = null, tint = palette.faint, modifier = Modifier.size(18.dp))
    }
}

/** The small caps heading of a card or list. */
@Composable
fun SectionTitle(text: String, modifier: Modifier = Modifier) {
    Text(
        text = text.uppercase(),
        fontSize = 11.sp,
        fontWeight = FontWeight.Bold,
        letterSpacing = 0.6.sp,
        color = LocalCrocPalette.current.faint,
        modifier = modifier,
    )
}

/** One choice out of a few short ones. */
@Composable
fun <T> Segments(options: List<Pair<T, String>>, selected: T, onSelect: (T) -> Unit) {
    val palette = LocalCrocPalette.current
    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(4.dp)) {
        options.forEach { (value, label) ->
            val active = value == selected
            Box(
                contentAlignment = Alignment.Center,
                modifier = Modifier
                    .weight(1f)
                    .height(38.dp)
                    .clip(RoundedCornerShape(8.dp))
                    .background(if (active) palette.leafSoft else palette.inset)
                    .border(1.dp, if (active) palette.leafBorder else palette.border, RoundedCornerShape(8.dp))
                    .clickable(role = Role.RadioButton) { onSelect(value) },
            ) {
                Text(
                    text = label,
                    fontSize = 12.sp,
                    fontWeight = FontWeight.SemiBold,
                    color = if (active) palette.leaf else palette.muted,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.padding(horizontal = 6.dp),
                )
            }
        }
    }
}

@Composable
fun PrimaryButton(label: String, modifier: Modifier = Modifier, enabled: Boolean = true, onClick: () -> Unit) {
    val palette = LocalCrocPalette.current
    Button(
        onClick = onClick,
        enabled = enabled,
        modifier = modifier.height(46.dp),
        shape = RoundedCornerShape(10.dp),
        contentPadding = PaddingValues(horizontal = 12.dp),
        colors = ButtonDefaults.buttonColors(
            containerColor = palette.amber,
            contentColor = palette.amberInk,
            disabledContainerColor = palette.hover,
            disabledContentColor = palette.faint,
        ),
    ) { Text(label, fontSize = 13.sp, fontWeight = FontWeight.Bold, maxLines = 1, overflow = TextOverflow.Ellipsis) }
}

@Composable
fun SecondaryButton(label: String, modifier: Modifier = Modifier, enabled: Boolean = true, danger: Boolean = false, onClick: () -> Unit) {
    val palette = LocalCrocPalette.current
    OutlinedButton(
        onClick = onClick,
        enabled = enabled,
        modifier = modifier.height(46.dp),
        shape = RoundedCornerShape(10.dp),
        contentPadding = PaddingValues(horizontal = 12.dp),
        border = BorderStroke(1.dp, if (danger) palette.dangerBorder else palette.borderStrong),
        colors = ButtonDefaults.outlinedButtonColors(
            contentColor = if (danger) palette.danger else palette.ink,
            disabledContentColor = palette.faint,
        ),
    ) { Text(label, fontSize = 13.sp, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis) }
}

/** A small text action inside a card, with a touch area that is large enough. */
@Composable
fun TextAction(label: String, color: Color, modifier: Modifier = Modifier, onClick: () -> Unit) {
    Text(
        text = label,
        fontSize = 12.5.sp,
        fontWeight = FontWeight.SemiBold,
        color = color,
        maxLines = 1,
        modifier = modifier.clip(RoundedCornerShape(8.dp)).clickable(role = Role.Button, onClick = onClick).padding(horizontal = 6.dp, vertical = 10.dp),
    )
}

/** A coloured note, for example an error or a warning. */
@Composable
fun Note(text: String, danger: Boolean = false) {
    val palette = LocalCrocPalette.current
    Surface(
        color = if (danger) palette.dangerSoft else palette.leafSoft,
        shape = RoundedCornerShape(10.dp),
        border = BorderStroke(1.dp, if (danger) palette.dangerBorder else palette.leafBorder),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Text(text, fontSize = 12.5.sp, lineHeight = 18.sp, color = if (danger) palette.danger else palette.leaf, modifier = Modifier.padding(12.dp))
    }
}

/** The frame of a screen above the tabs: a back row and content that scrolls. */
@Composable
fun OverlayScreen(title: String, onBack: () -> Unit, footer: @Composable () -> Unit = {}, content: @Composable ColumnScope.() -> Unit) {
    val palette = LocalCrocPalette.current
    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(palette.canvas)
            .statusBarsPadding()
            .navigationBarsPadding()
            .imePadding()
            .padding(horizontal = 16.dp, vertical = 10.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            modifier = Modifier.clip(RoundedCornerShape(8.dp)).clickable(role = Role.Button, onClick = onBack).padding(vertical = 10.dp),
        ) {
            Icon(CrocIcons.ArrowLeft, contentDescription = stringResource(R.string.back), tint = palette.ink, modifier = Modifier.size(20.dp))
            Text(title, fontSize = 17.sp, fontWeight = FontWeight.Bold, color = palette.ink, maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
        Column(
            modifier = Modifier.weight(1f).verticalScroll(rememberScrollState()),
            verticalArrangement = Arrangement.spacedBy(14.dp),
            content = content,
        )
        footer()
    }
}

fun Context.pasteFromClipboard(): String? {
    val item = getSystemService(ClipboardManager::class.java)?.primaryClip?.getItemAt(0) ?: return null
    return item.coerceToText(this)?.toString()?.takeIf { it.isNotBlank() }
}

fun Context.shareText(text: String) {
    val send = Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, text)
    startActivity(Intent.createChooser(send, null))
}
