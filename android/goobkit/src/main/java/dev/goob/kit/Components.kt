// GoobKit's controls for Compose, drawn from the tokens the way ui/src/components draws them on the desktop:
// settings groups and rows, the switch, buttons, round icon buttons, notices and a segmented control. Sizes are the
// desktop's scaled up to touch (GoobTouch); colours, radii, spacing and type are the tokens unchanged.

package dev.goob.kit

import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Icon
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.scale
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.compositeOver
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp

/** The desktop's control sizes made big enough for a finger (48 dp is Android's minimum touch target). */
object GoobTouch {
    val rowHeight = 52.dp        // --row-height 36px
    val controlHeight = 40.dp    // --control-height 30px
    val roundButton = 52.dp      // round icon button, lg 44px
    val iconSize = 22.dp         // --icon-size 18px
    val switchWidth = 44.dp      // the switch, 34 × 20 px scaled by 1.3
    val switchHeight = 26.dp
}

/** color-mix(in srgb, a p%, b). */
fun mixColor(a: Color, b: Color, p: Float): Color = a.copy(alpha = p).compositeOver(b)

// ---------- Panes ----------

/**
 * A full-screen pane: the title (21 sp semibold, as the desktop's pane titles), an optional back button, and its
 * content in a scrolling column on --surface with --space-7 between groups.
 */
@Composable
fun GoobPane(
    title: String,
    onBack: (() -> Unit)? = null,
    subtitle: (@Composable () -> Unit)? = null,
    content: @Composable ColumnScope.() -> Unit,
) {
    val c = GoobTheme.colors
    Column(Modifier.fillMaxSize().background(c.surface).windowInsetsPadding(WindowInsets.safeDrawing)) {
        Row(
            Modifier.fillMaxWidth().padding(start = if (onBack != null) GoobSpacing.s4 else GoobSpacing.s6, end = GoobSpacing.s6, top = GoobSpacing.s5),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            if (onBack != null) {
                GoobIconButton(GoobIcons.ArrowLeft, "Back", onBack)
                Spacer(Modifier.width(GoobSpacing.s2))
            }
            Text(title, style = GoobType.xxl, color = c.text, modifier = Modifier.semantics { heading() })
        }
        Column(
            Modifier.fillMaxSize().verticalScroll(rememberScrollState())
                .padding(start = GoobSpacing.s6, end = GoobSpacing.s6, top = GoobSpacing.s2, bottom = GoobSpacing.s8),
            verticalArrangement = Arrangement.spacedBy(GoobSpacing.s7),
        ) {
            if (subtitle != null) subtitle()
            content()
        }
    }
}

/** A group of rows on --raised with hairlines between them, a title above and a short explanation below. */
@Composable
fun SettingsGroup(title: String? = null, footer: String? = null, content: @Composable ColumnScope.() -> Unit) {
    val c = GoobTheme.colors
    Column(verticalArrangement = Arrangement.spacedBy(GoobSpacing.s3)) {
        if (title != null) Text(title, Modifier.padding(horizontal = GoobSpacing.s5).semantics { heading() },
            style = GoobType.groupTitle, color = c.text2)
        // The hairlines are the group's own colour showing through 0.5 dp gaps between the rows.
        Column(
            Modifier.fillMaxWidth().clip(GoobRadii.lg).border(0.5.dp, c.separator, GoobRadii.lg).background(c.separator),
            verticalArrangement = Arrangement.spacedBy(0.5.dp),
        ) { content() }
        if (footer != null) Text(footer, Modifier.padding(horizontal = GoobSpacing.s5), style = GoobType.sm, color = c.text2)
    }
}

/** One row: an optional icon, the title and a short description, and its control at the end. */
@Composable
fun SettingsRow(
    title: String,
    description: String? = null,
    icon: ImageVector? = null,
    onClick: (() -> Unit)? = null,
    enabled: Boolean = true,
    modifier: Modifier = Modifier,
    control: (@Composable RowScope.() -> Unit)? = null,
) {
    val c = GoobTheme.colors
    Row(
        modifier.fillMaxWidth().background(c.raised)
            .then(if (onClick != null) Modifier.clickable(enabled = enabled, onClick = onClick) else Modifier)
            .heightIn(min = GoobTouch.rowHeight).padding(horizontal = GoobSpacing.s5, vertical = GoobSpacing.s4)
            .alpha(if (enabled) 1f else 0.45f),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(GoobSpacing.s5),
    ) {
        if (icon != null) Icon(icon, null, Modifier.size(GoobTouch.iconSize), tint = c.text2)
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(1.dp)) {
            Text(title, style = GoobType.lg, color = c.text)
            if (!description.isNullOrEmpty()) Text(description, style = GoobType.md, color = c.text2)
        }
        if (control != null) Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(GoobSpacing.s4), content = control)
    }
}

/** A row whose whole width toggles its switch. */
@Composable
fun SwitchRow(title: String, checked: Boolean, onChange: (Boolean) -> Unit, description: String? = null, enabled: Boolean = true) {
    val c = GoobTheme.colors
    Row(
        Modifier.fillMaxWidth().background(c.raised)
            .toggleable(checked, enabled = enabled, role = Role.Switch, onValueChange = onChange)
            .heightIn(min = GoobTouch.rowHeight).padding(horizontal = GoobSpacing.s5, vertical = GoobSpacing.s4)
            .alpha(if (enabled) 1f else 0.45f),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(GoobSpacing.s5),
    ) {
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(1.dp)) {
            Text(title, style = GoobType.lg, color = c.text)
            if (!description.isNullOrEmpty()) Text(description, style = GoobType.md, color = c.text2)
        }
        GoobSwitchTrack(checked)
    }
}

/** A row that opens another pane: one-colour icon, title, an optional value, and a chevron. */
@Composable
fun NavRow(title: String, icon: ImageVector?, onClick: () -> Unit, value: String? = null, attention: Boolean = false) {
    val c = GoobTheme.colors
    SettingsRow(title, icon = icon, onClick = onClick) {
        if (attention) Box(Modifier.size(8.dp).background(c.dangerText, CircleShape).semantics { contentDescription = "Needs attention" })
        if (value != null) Text(value, style = GoobType.md, color = c.text2)
        Icon(GoobIcons.ChevronRight, null, Modifier.size(18.dp), tint = c.text3)
    }
}

// ---------- Controls ----------

/** The switch as drawn (no input of its own): the track in the accent when on, --switch-off when off. */
@Composable
fun GoobSwitchTrack(checked: Boolean) {
    val c = GoobTheme.colors
    val track by animateColorAsState(if (checked) c.accent else c.switchOff, tween(GoobMotion.NORMAL), label = "track")
    val knob by animateDpAsState(if (checked) GoobTouch.switchWidth - GoobTouch.switchHeight else 0.dp, tween(GoobMotion.NORMAL), label = "knob")
    Box(Modifier.size(GoobTouch.switchWidth, GoobTouch.switchHeight).clip(GoobRadii.full).background(track)) {
        Box(Modifier.offset { IntOffset(knob.roundToPx(), 0) }.padding(3.dp).size(GoobTouch.switchHeight - 6.dp).background(Color.White, CircleShape))
    }
}

/** A switch on its own (prefer SwitchRow, where the whole row toggles). */
@Composable
fun GoobSwitch(checked: Boolean, onChange: (Boolean) -> Unit, enabled: Boolean = true, label: String? = null) {
    Box(
        Modifier.toggleable(checked, enabled = enabled, role = Role.Switch, onValueChange = onChange)
            .then(if (label != null) Modifier.semantics { contentDescription = label } else Modifier)
            .alpha(if (enabled) 1f else 0.45f),
    ) { GoobSwitchTrack(checked) }
}

enum class ButtonVariant { Primary, Secondary, Plain, Danger }

@Composable
fun GoobButton(
    text: String,
    onClick: () -> Unit,
    variant: ButtonVariant = ButtonVariant.Secondary,
    icon: ImageVector? = null,
    enabled: Boolean = true,
    modifier: Modifier = Modifier,
) {
    val c = GoobTheme.colors
    val src = remember { MutableInteractionSource() }
    val pressed by src.collectIsPressedAsState()
    val (bg, fg) = when (variant) {
        ButtonVariant.Primary -> (if (pressed) mixColor(c.accent, Color.Black, 0.82f) else c.accent) to c.onAccent
        ButtonVariant.Danger -> (if (pressed) mixColor(c.danger, Color.Black, 0.82f) else c.danger) to c.onDanger
        ButtonVariant.Secondary -> (if (pressed) mixColor(c.text, c.field, 0.10f) else c.field) to c.text
        ButtonVariant.Plain -> (if (pressed) c.pressed else Color.Transparent) to c.accentText
    }
    Row(
        modifier.heightIn(min = GoobTouch.controlHeight).clip(GoobRadii.lg).background(bg)
            .then(if (variant == ButtonVariant.Secondary) Modifier.border(1.dp, c.fieldBorder, GoobRadii.lg) else Modifier)
            .clickable(src, null, enabled = enabled, role = Role.Button, onClick = onClick)
            .padding(horizontal = if (variant == ButtonVariant.Plain) GoobSpacing.s4 else GoobSpacing.s6)
            .alpha(if (enabled) 1f else 0.45f),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(GoobSpacing.s3, Alignment.CenterHorizontally),
    ) {
        if (icon != null) Icon(icon, null, Modifier.size(18.dp), tint = fg)
        Text(text, style = GoobType.base.copy(fontWeight = if (variant == ButtonVariant.Primary || variant == ButtonVariant.Danger) FontWeight.SemiBold else FontWeight.Medium),
            color = fg, maxLines = 1)
    }
}

/** A plain icon button (--text-2 at rest, the accent text colour when on). */
@Composable
fun GoobIconButton(icon: ImageVector, label: String, onClick: () -> Unit, on: Boolean = false, enabled: Boolean = true) {
    val c = GoobTheme.colors
    Box(
        Modifier.size(48.dp).clip(GoobRadii.md)
            .clickable(enabled = enabled, role = Role.Button, onClick = onClick)
            .semantics { contentDescription = label }.alpha(if (enabled) 1f else 0.4f),
        contentAlignment = Alignment.Center,
    ) { Icon(icon, null, Modifier.size(GoobTouch.iconSize), tint = if (on) c.accentText else c.text) }
}

enum class RoundStyle { Fill, Accent }

/**
 * A round icon button: on --fill in the text colour; when `on`, the accent mixed 18% into the fill with the icon in
 * the accent text colour; `Accent` fills it with the accent (the one main action, such as play).
 */
@Composable
fun RoundIconButton(
    icon: ImageVector,
    label: String,
    onClick: () -> Unit,
    on: Boolean = false,
    style: RoundStyle = RoundStyle.Fill,
    enabled: Boolean = true,
    size: Dp = GoobTouch.roundButton,
) {
    val c = GoobTheme.colors
    val src = remember { MutableInteractionSource() }
    val pressed by src.collectIsPressedAsState()
    val (bg, fg) = when {
        style == RoundStyle.Accent -> (if (pressed) mixColor(c.accent, Color.Black, 0.82f) else c.accent) to c.onAccent
        on -> mixColor(c.accent, c.fill, 0.18f) to c.accentText
        else -> (if (pressed) mixColor(c.text, c.fill, 0.08f) else c.fill) to c.text
    }
    Box(
        Modifier.size(size).scale(if (pressed) 0.94f else 1f).clip(CircleShape).background(bg)
            .clickable(src, null, enabled = enabled, role = Role.Button, onClick = onClick)
            .semantics { contentDescription = label }.alpha(if (enabled) 1f else 0.4f),
        contentAlignment = Alignment.Center,
    ) { Icon(icon, null, Modifier.size(size * 0.42f), tint = fg) }
}

/** A round button with its name underneath, for the few quick actions on a home screen (no hover to show a tooltip). */
@Composable
fun QuickAction(icon: ImageVector, label: String, onClick: () -> Unit, on: Boolean = false, enabled: Boolean = true) {
    val c = GoobTheme.colors
    Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(GoobSpacing.s3),
        modifier = Modifier.width(84.dp)) {
        RoundIconButton(icon, label, onClick, on = on, enabled = enabled)
        Text(label, style = GoobType.sm, color = if (enabled) c.text2 else c.text3, maxLines = 2, overflow = TextOverflow.Ellipsis,
            textAlign = androidx.compose.ui.text.style.TextAlign.Center)
    }
}

enum class NoticeTone { Info, Warning, Error }

/** A short notice: info (the accent 12% over the background), warning or error, with an optional action. */
@Composable
fun Notice(text: String, tone: NoticeTone = NoticeTone.Info, action: String? = null, onAction: (() -> Unit)? = null) {
    val c = GoobTheme.colors
    val (bg, fg) = when (tone) {
        NoticeTone.Info -> mixColor(c.accent, c.bg, 0.12f) to c.text
        NoticeTone.Warning -> c.notice to c.onNotice
        NoticeTone.Error -> c.errorBg to c.onError
    }
    Row(
        Modifier.fillMaxWidth().clip(GoobRadii.md).background(bg).heightIn(min = 44.dp)
            .padding(start = GoobSpacing.s5, end = GoobSpacing.s3, top = GoobSpacing.s3, bottom = GoobSpacing.s3),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(GoobSpacing.s4),
    ) {
        Text(text, Modifier.weight(1f), style = GoobType.md, color = fg)
        if (action != null && onAction != null) {
            Box(Modifier.clip(GoobRadii.sm).clickable(role = Role.Button, onClick = onAction).heightIn(min = 40.dp)
                .padding(horizontal = GoobSpacing.s4), contentAlignment = Alignment.Center) {
                Text(action, style = GoobType.md.copy(fontWeight = FontWeight.SemiBold), color = fg)
            }
        }
    }
}

/** A segmented control: the choices side by side on --fill, the chosen one raised; `fill` spreads them over the width. */
@Composable
fun <T> Segmented(options: List<Pair<T, String>>, selected: T, fill: Boolean = false, onSelect: (T) -> Unit) {
    val c = GoobTheme.colors
    Row((if (fill) Modifier.fillMaxWidth() else Modifier).clip(GoobRadii.md).background(c.fill).padding(2.dp)) {
        options.forEach { (v, label) ->
            val on = v == selected
            Box(
                (if (fill) Modifier.weight(1f) else Modifier).clip(GoobRadii.sm).background(if (on) c.raised else Color.Transparent)
                    .selectable(on, role = Role.RadioButton) { onSelect(v) }
                    .heightIn(min = 36.dp).padding(horizontal = GoobSpacing.s5),
                contentAlignment = Alignment.Center,
            ) { Text(label, style = GoobType.md.copy(fontWeight = if (on) FontWeight.SemiBold else FontWeight.Normal), color = c.text) }
        }
    }
}

/** Text in the theme's colours for content that sits on its own (CompositionLocal for icons inside). */
@Composable
fun WithContentColor(color: Color, content: @Composable () -> Unit) =
    CompositionLocalProvider(LocalContentColor provides color, content = content)
