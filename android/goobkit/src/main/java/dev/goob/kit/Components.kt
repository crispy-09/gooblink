// GoobKit's controls for Compose, drawn from the tokens the way ui/src/components draws them on the desktop:
// the framed look (the screen as the frame, sections as outlined cards), settings groups and rows, the switch, pill
// buttons, plain and round icon buttons, quick-action tiles, notices, a segmented control, the dialog and menu. Sizes are the
// desktop's scaled up to touch (GoobTouch); colours, radii, spacing and type are the tokens unchanged.

package dev.goob.kit

import androidx.compose.foundation.BorderStroke
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.minimumInteractiveComponentSize
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.sp
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.window.Dialog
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
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.height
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
    val buttonHeight = 44.dp     // a pill button (lg 40px), inside a 48 dp touch target
    val switchWidth = 44.dp      // the switch, 34 × 20 px scaled by 1.3
    val switchHeight = 26.dp
}

/** color-mix(in srgb, a p%, b). */
fun mixColor(a: Color, b: Color, p: Float): Color = a.copy(alpha = p).compositeOver(b)

// ---------- Panes ----------

/** The phone's own type sizes on top of GoobType: pane titles are the desktop's bold page titles. */
object GoobPhoneType {
    val paneTitle = TextStyle(fontSize = 28.sp, lineHeight = 34.sp, fontWeight = FontWeight.Bold)
}

/** The outline of outlined buttons and tiles (IconButton `outlined` on the desktop: --text at 16%). */
@Composable
fun outlineColor(): Color = GoobTheme.colors.text.copy(alpha = 0.16f)

/**
 * A full-screen pane, the phone's form of the desktop's framed window: the screen is the frame (--frame), with an
 * optional back button in a bar on it (no hairline), then the bold title, an optional subtitle, and the content in
 * a scrolling column with --space-7 between sections. Sections are cards (SettingsGroup, GoobCard) on the frame.
 */
@Composable
fun GoobPane(
    title: String,
    onBack: (() -> Unit)? = null,
    leading: (@Composable () -> Unit)? = null,
    subtitle: (@Composable () -> Unit)? = null,
    content: @Composable ColumnScope.() -> Unit,
) {
    val c = GoobTheme.colors
    Column(Modifier.fillMaxSize().background(c.frame).windowInsetsPadding(WindowInsets.safeDrawing)) {
        if (onBack != null) Row(Modifier.fillMaxWidth().padding(start = GoobSpacing.s3, top = GoobSpacing.s2)) {
            GoobIconButton(GoobIcons.ArrowLeft, "Back", onBack)
        }
        Column(
            Modifier.fillMaxSize().verticalScroll(rememberScrollState())
                .padding(start = GoobSpacing.s6, end = GoobSpacing.s6, top = if (onBack != null) GoobSpacing.s2 else GoobSpacing.s7, bottom = GoobSpacing.s8),
            verticalArrangement = Arrangement.spacedBy(GoobSpacing.s7),
        ) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(GoobSpacing.s5)) {
                if (leading != null) leading()
                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(GoobSpacing.s2)) {
                    Text(title, style = GoobPhoneType.paneTitle, color = c.text, modifier = Modifier.semantics { heading() })
                    if (subtitle != null) subtitle()
                }
            }
            content()
        }
    }
}

/** The framed window's card: --card, a thin --card-border outline and the 14 dp card radius. */
@Composable
fun GoobCard(modifier: Modifier = Modifier, content: @Composable ColumnScope.() -> Unit) {
    val c = GoobTheme.colors
    Column(
        modifier.fillMaxWidth().clip(GoobRadii.card).background(c.card).border(1.dp, c.cardBorder, GoobRadii.card),
        content = content,
    )
}

/** A section's title above its card (the desktop's group title). */
@Composable
fun SectionTitle(title: String) {
    Text(title, Modifier.padding(horizontal = GoobSpacing.s5).semantics { heading() },
        style = GoobType.groupTitle.copy(fontSize = GoobType.md.fontSize), color = GoobTheme.colors.text2)
}

/**
 * A group of rows in a card with hairlines between them, a title above and a short explanation below. On the phone
 * the groups sit straight on the frame, so they take the card's look (there is no page card to nest them in).
 */
@Composable
fun SettingsGroup(title: String? = null, footer: String? = null, content: @Composable ColumnScope.() -> Unit) {
    val c = GoobTheme.colors
    Column(verticalArrangement = Arrangement.spacedBy(GoobSpacing.s4)) {
        if (title != null) SectionTitle(title)
        // The hairlines are --separator showing through 0.5 dp gaps between the rows (each row is on --card).
        Column(
            Modifier.fillMaxWidth().clip(GoobRadii.card).border(1.dp, c.cardBorder, GoobRadii.card).background(c.separator),
            verticalArrangement = Arrangement.spacedBy(0.5.dp),
        ) { content() }
        if (footer != null) Text(footer, Modifier.padding(horizontal = GoobSpacing.s5), style = GoobType.md, color = c.text2)
    }
}

/** A block of free content inside a SettingsGroup (on --card, padded like a row). */
@Composable
fun GroupBlock(
    horizontalAlignment: Alignment.Horizontal = Alignment.Start,
    content: @Composable ColumnScope.() -> Unit,
) {
    Column(
        Modifier.fillMaxWidth().background(GoobTheme.colors.card).padding(GoobSpacing.s6),
        horizontalAlignment = horizontalAlignment,
        verticalArrangement = Arrangement.spacedBy(GoobSpacing.s5),
        content = content,
    )
}

/**
 * One row: an optional icon, the title and a short description, and its control at the end. A wide control (a
 * button, a segmented control) moves under the text when beside it the text would get too narrow (a small phone, a
 * large font size); `inline` keeps it beside the text whatever the width (switches, chevrons).
 */
@Composable
fun SettingsRow(
    title: String,
    description: String? = null,
    icon: ImageVector? = null,
    onClick: (() -> Unit)? = null,
    enabled: Boolean = true,
    modifier: Modifier = Modifier,
    inline: Boolean = false,
    control: (@Composable RowScope.() -> Unit)? = null,
) {
    val c = GoobTheme.colors
    val fontScale = LocalDensity.current.fontScale
    Layout(
        modifier = modifier.fillMaxWidth().background(c.card)
            .then(if (onClick != null) Modifier.clickable(enabled = enabled, onClick = onClick) else Modifier)
            .heightIn(min = GoobTouch.rowHeight).padding(horizontal = GoobSpacing.s6, vertical = GoobSpacing.s5)
            .alpha(if (enabled) 1f else 0.45f),
        content = {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(GoobSpacing.s5)) {
                if (icon != null) Icon(icon, null, Modifier.size(GoobTouch.iconSize), tint = c.text)
                Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    Text(title, style = GoobType.lg.copy(fontSize = 16.sp, lineHeight = 22.sp), color = c.text)
                    if (!description.isNullOrEmpty()) Text(description, style = GoobType.md.copy(fontSize = 14.sp, lineHeight = 19.sp), color = c.text2)
                }
            }
            if (control != null) Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(GoobSpacing.s4), content = control)
        },
    ) { measurables, constraints ->
        val width = constraints.maxWidth
        val gap = GoobSpacing.s5.roundToPx()
        val loose = constraints.copy(minWidth = 0, minHeight = 0)
        val ctrl = measurables.getOrNull(1)?.measure(loose.copy(maxWidth = width))
        val textMin = (120.dp * fontScale.coerceAtMost(2f)).roundToPx()
        val stacked = ctrl != null && !inline && ctrl.width + gap + textMin > width
        if (ctrl == null || stacked) {
            val text = measurables[0].measure(loose.copy(maxWidth = width))
            val below = GoobSpacing.s5.roundToPx()
            val h = maxOf(constraints.minHeight, text.height + (ctrl?.let { below + it.height } ?: 0))
            layout(width, h) {
                val top = if (ctrl == null) (h - text.height) / 2 else 0
                text.placeRelative(0, top)
                ctrl?.placeRelative(0, text.height + below)
            }
        } else {
            val text = measurables[0].measure(loose.copy(maxWidth = (width - ctrl.width - gap).coerceAtLeast(0)))
            val h = maxOf(constraints.minHeight, text.height, ctrl.height)
            layout(width, h) {
                text.placeRelative(0, (h - text.height) / 2)
                ctrl.placeRelative(width - ctrl.width, (h - ctrl.height) / 2)
            }
        }
    }
}

/** A row whose whole width toggles its switch. */
@Composable
fun SwitchRow(title: String, checked: Boolean, onChange: (Boolean) -> Unit, description: String? = null, enabled: Boolean = true) {
    SettingsRow(title, description, enabled = enabled, inline = true,
        modifier = Modifier.toggleable(checked, enabled = enabled, role = Role.Switch, onValueChange = onChange)) {
        GoobSwitchTrack(checked)
    }
}

/** A row that opens another pane: one-colour icon, title, an optional value, and a chevron. */
@Composable
fun NavRow(title: String, icon: ImageVector?, onClick: () -> Unit, value: String? = null, attention: Boolean = false) {
    val c = GoobTheme.colors
    SettingsRow(title, icon = icon, onClick = onClick, inline = true) {
        if (attention) Box(Modifier.size(8.dp).background(c.dangerText, CircleShape).semantics { contentDescription = "Needs attention" })
        if (value != null) Text(value, style = GoobType.base, color = c.text2)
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

/**
 * A text button as a pill (the desktop's `pill` buttons): Primary is the accent filled (the one main action), Danger
 * the danger fill, Secondary outlined on whatever it sits on, Plain accent text. 44 dp tall inside a 48 dp target.
 */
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
        ButtonVariant.Secondary -> (if (pressed) c.pressed else Color.Transparent) to c.text
        ButtonVariant.Plain -> (if (pressed) c.pressed else Color.Transparent) to c.accentText
    }
    val outline = outlineColor()
    Row(
        modifier.minimumInteractiveComponentSize().heightIn(min = GoobTouch.buttonHeight).clip(GoobRadii.full).background(bg)
            .then(if (variant == ButtonVariant.Secondary) Modifier.border(1.dp, outline, GoobRadii.full) else Modifier)
            .clickable(src, null, enabled = enabled, role = Role.Button, onClick = onClick)
            .padding(start = if (icon != null && variant != ButtonVariant.Plain) GoobSpacing.s6 else GoobSpacing.s7,
                end = if (variant == ButtonVariant.Plain) GoobSpacing.s5 else GoobSpacing.s7)
            .alpha(if (enabled) 1f else 0.45f),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(GoobSpacing.s4, Alignment.CenterHorizontally),
    ) {
        if (icon != null) Icon(icon, null, Modifier.size(20.dp), tint = fg)
        Text(text, style = GoobType.lg.copy(fontWeight = if (variant == ButtonVariant.Primary || variant == ButtonVariant.Danger) FontWeight.SemiBold else FontWeight.Medium),
            color = fg, textAlign = TextAlign.Center, modifier = Modifier.padding(vertical = GoobSpacing.s3))
    }
}

/** A plain icon button (--text at rest, the accent text colour when on). 48 dp. */
@Composable
fun GoobIconButton(icon: ImageVector, label: String, onClick: () -> Unit, on: Boolean = false, enabled: Boolean = true) {
    val c = GoobTheme.colors
    Box(
        Modifier.size(48.dp).clip(CircleShape)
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

/**
 * A quick action: the desktop panel's outlined button, widened into a tile with its name inside it (a phone has no
 * hover for a tooltip). Give it `Modifier.weight(1f)` in a row so the tiles share the width; `wide` lays the icon
 * beside the name instead, for a stack of full-width tiles when three side by side would cut the names.
 */
@Composable
fun QuickAction(
    icon: ImageVector,
    label: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    on: Boolean = false,
    enabled: Boolean = true,
    wide: Boolean = false,
) {
    val c = GoobTheme.colors
    val src = remember { MutableInteractionSource() }
    val pressed by src.collectIsPressedAsState()
    val box = modifier.heightIn(min = if (wide) 56.dp else 84.dp).clip(GoobRadii.card).background(if (pressed) c.pressed else Color.Transparent)
        .border(1.dp, outlineColor(), GoobRadii.card)
        .clickable(src, null, enabled = enabled, role = Role.Button, onClick = onClick)
        .alpha(if (enabled) 1f else 0.45f)
    val tint = if (on) c.accentText else c.text
    val style = GoobType.md.copy(fontWeight = FontWeight.Medium)
    if (wide) Row(box.padding(horizontal = GoobSpacing.s6, vertical = GoobSpacing.s5), verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(GoobSpacing.s5)) {
        Icon(icon, null, Modifier.size(GoobTouch.iconSize), tint = tint)
        Text(label, style = style.copy(fontSize = GoobType.lg.fontSize, lineHeight = GoobType.lg.lineHeight), color = c.text)
    } else Column(
        box.padding(horizontal = GoobSpacing.s4, vertical = GoobSpacing.s6),
        horizontalAlignment = Alignment.CenterHorizontally,
        // From the top, so the icons line up when one name takes two lines.
        verticalArrangement = Arrangement.spacedBy(GoobSpacing.s4),
    ) {
        Icon(icon, null, Modifier.size(GoobTouch.iconSize), tint = tint)
        Text(label, style = style, color = c.text, textAlign = TextAlign.Center)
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
        Modifier.fillMaxWidth().clip(GoobRadii.card).background(bg).heightIn(min = 52.dp)
            .padding(start = GoobSpacing.s6, end = GoobSpacing.s3, top = GoobSpacing.s3, bottom = GoobSpacing.s3),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(GoobSpacing.s4),
    ) {
        Text(text, Modifier.weight(1f), style = GoobType.base, color = fg)
        if (action != null && onAction != null) {
            Box(Modifier.clip(GoobRadii.full).clickable(role = Role.Button, onClick = onAction).heightIn(min = 48.dp)
                .padding(horizontal = GoobSpacing.s5), contentAlignment = Alignment.Center) {
                Text(action, style = GoobType.base.copy(fontWeight = FontWeight.SemiBold), color = fg)
            }
        }
    }
}

/**
 * A dialog as the desktop's: on --raised with a thin outline and the card radius, title, text, and its actions at
 * the bottom right (the main one last). `content`, when given, goes between the text and the actions.
 */
@Composable
fun GoobDialog(
    title: String,
    text: String,
    onDismiss: () -> Unit,
    content: (@Composable () -> Unit)? = null,
    actions: @Composable RowScope.() -> Unit,
) {
    val c = GoobTheme.colors
    Dialog(onDismissRequest = onDismiss) {
        Column(
            Modifier.fillMaxWidth().clip(GoobRadii.card).background(c.raised).border(1.dp, c.cardBorder, GoobRadii.card)
                .padding(start = GoobSpacing.s7, end = GoobSpacing.s5, top = GoobSpacing.s7, bottom = GoobSpacing.s5),
            verticalArrangement = Arrangement.spacedBy(GoobSpacing.s5),
        ) {
            Text(title, Modifier.padding(end = GoobSpacing.s4).semantics { heading() }, style = GoobType.xl.copy(fontSize = 20.sp, lineHeight = 26.sp), color = c.text)
            Text(text, Modifier.padding(end = GoobSpacing.s4), style = GoobType.base.copy(fontSize = 15.sp, lineHeight = 21.sp), color = c.text2)
            content?.invoke()
            Row(Modifier.fillMaxWidth().padding(top = GoobSpacing.s3), horizontalArrangement = Arrangement.spacedBy(GoobSpacing.s4, Alignment.End),
                verticalAlignment = Alignment.CenterVertically, content = actions)
        }
    }
}

/** A pop-up list (the desktop's Menu): --raised, a 0.5 dp --separator outline, --radius-lg. */
@Composable
fun GoobMenu(expanded: Boolean, onDismiss: () -> Unit, content: @Composable ColumnScope.() -> Unit) {
    val c = GoobTheme.colors
    DropdownMenu(expanded = expanded, onDismissRequest = onDismiss, shape = GoobRadii.card, containerColor = c.raised,
        border = BorderStroke(0.5.dp, c.cardBorder), tonalElevation = 0.dp, content = content)
}

/** A segmented control: the choices side by side on --fill, the chosen one raised; `fill` spreads them over the width. */
@Composable
fun <T> Segmented(options: List<Pair<T, String>>, selected: T, fill: Boolean = false, onSelect: (T) -> Unit) {
    val c = GoobTheme.colors
    val measurer = rememberTextMeasurer()
    val style = GoobType.md.copy(fontWeight = FontWeight.SemiBold)
    BoxWithConstraints(if (fill) Modifier.fillMaxWidth() else Modifier) {
        // Side by side unless a choice's name would have to break inside a word (a small phone, a large font size):
        // then the choices go one under the other, still in the one control.
        val pad = GoobSpacing.s4
        val slot = (maxWidth - 6.dp) / options.size - pad * 2
        val slotPx = with(LocalDensity.current) { slot.toPx() }
        val stacked = fill && options.any { (_, label) ->
            label.split(' ').any { word -> measurer.measure(word, style).size.width > slotPx }
        }
        val segment = @Composable { mod: Modifier, v: T, label: String ->
            val on = v == selected
            Box(
                mod.clip(GoobRadii.md).background(if (on) c.raised else Color.Transparent)
                    .selectable(on, role = Role.RadioButton) { onSelect(v) }
                    .heightIn(min = 42.dp).padding(horizontal = pad, vertical = GoobSpacing.s2),
                contentAlignment = Alignment.Center,
            ) { Text(label, style = style.copy(fontWeight = if (on) FontWeight.SemiBold else FontWeight.Normal), color = if (on) c.text else c.text2, textAlign = TextAlign.Center) }
        }
        val box = (if (fill) Modifier.fillMaxWidth() else Modifier).clip(GoobRadii.lg).background(c.fill).padding(3.dp)
        if (stacked) Column(box, verticalArrangement = Arrangement.spacedBy(2.dp)) {
            options.forEach { (v, label) -> segment(Modifier.fillMaxWidth(), v, label) }
        } else Row(box.height(IntrinsicSize.Min), horizontalArrangement = Arrangement.spacedBy(2.dp)) {
            options.forEach { (v, label) -> segment(if (fill) Modifier.weight(1f).fillMaxHeight() else Modifier.fillMaxHeight(), v, label) }
        }
    }
}

/** Text in the theme's colours for content that sits on its own (CompositionLocal for icons inside). */
@Composable
fun WithContentColor(color: Color, content: @Composable () -> Unit) =
    CompositionLocalProvider(LocalContentColor provides color, content = content)
