package io.github.croccoc.app

import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.path
import androidx.compose.ui.unit.dp

data class CrocPalette(
    val canvas: Color,
    val chrome: Color,
    val surface: Color,
    val elevated: Color,
    val inset: Color,
    val hover: Color,
    val border: Color,
    val borderStrong: Color,
    val ink: Color,
    val muted: Color,
    val faint: Color,
    val amber: Color,
    val amberSoft: Color,
    val amberBorder: Color,
    val amberInk: Color,
    val amberText: Color,
    val flame: Color,
    val leaf: Color,
    val leafSoft: Color,
    val leafBorder: Color,
    val info: Color,
    val infoSoft: Color,
    val danger: Color,
    val dangerSoft: Color,
    val dangerBorder: Color,
    val markBg: Color,
    val markBorder: Color,
)

private val DarkPalette = CrocPalette(
    canvas = Color(0xFF0F1215),
    chrome = Color(0xFF15191D),
    surface = Color(0xFF1B2026),
    elevated = Color(0xFF222830),
    inset = Color(0xFF12161A),
    hover = Color(0xFF262D36),
    border = Color(0xFF2A323B),
    borderStrong = Color(0xFF3A4552),
    ink = Color(0xFFF2F4F0),
    muted = Color(0xFFB4C0BE),
    faint = Color(0xFF8E9D9F),
    amber = Color(0xFFFFC247),
    amberSoft = Color(0xFF2D2412),
    amberBorder = Color(0xFF5C4618),
    amberInk = Color(0xFF1E1505),
    amberText = Color(0xFFFFC247),
    flame = Color(0xFFFF7A2F),
    leaf = Color(0xFF8EE064),
    leafSoft = Color(0xFF1A2D20),
    leafBorder = Color(0xFF2D5238),
    info = Color(0xFF6CC4FF),
    infoSoft = Color(0xFF142636),
    danger = Color(0xFFFF9482),
    dangerSoft = Color(0xFF341916),
    dangerBorder = Color(0xFF69302A),
    markBg = Color(0xFF241A12),
    markBorder = Color(0xFF4A2C16),
)

private val LightPalette = CrocPalette(
    canvas = Color(0xFFF4F5F2),
    chrome = Color(0xFFECEEE9),
    surface = Color(0xFFFFFFFF),
    elevated = Color(0xFFFFFFFF),
    inset = Color(0xFFEEF0EC),
    hover = Color(0xFFE5E8E2),
    border = Color(0xFFDCE0D8),
    borderStrong = Color(0xFFC1C8BE),
    ink = Color(0xFF161B19),
    muted = Color(0xFF47524E),
    faint = Color(0xFF4E5955),
    amber = Color(0xFFF5A623),
    amberSoft = Color(0xFFFFF4DE),
    amberBorder = Color(0xFFE5B869),
    amberInk = Color(0xFF1E1505),
    amberText = Color(0xFF92400E),
    flame = Color(0xFFB53B09),
    leaf = Color(0xFF166B36),
    leafSoft = Color(0xFFE4F5E9),
    leafBorder = Color(0xFFA7DAB8),
    info = Color(0xFF1A6FA8),
    infoSoft = Color(0xFFE6F2FA),
    danger = Color(0xFFC43A28),
    dangerSoft = Color(0xFFFDECE9),
    dangerBorder = Color(0xFFEBB6AE),
    markBg = Color(0xFFFFF4DE),
    markBorder = Color(0xFFF5A623),
)

val LocalCrocPalette = staticCompositionLocalOf { DarkPalette }

@Composable
fun CrocCocTheme(dark: Boolean, content: @Composable () -> Unit) {
    val palette = if (dark) DarkPalette else LightPalette
    val scheme = if (dark) {
        darkColorScheme(
            primary = palette.amber,
            onPrimary = palette.amberInk,
            secondary = palette.leaf,
            onSecondary = palette.amberInk,
            background = palette.canvas,
            onBackground = palette.ink,
            surface = palette.surface,
            onSurface = palette.ink,
            surfaceVariant = palette.elevated,
            onSurfaceVariant = palette.muted,
            outline = palette.borderStrong,
            outlineVariant = palette.border,
            error = palette.danger,
            errorContainer = palette.dangerSoft,
            onErrorContainer = palette.danger,
        )
    } else {
        lightColorScheme(
            primary = palette.amber,
            onPrimary = palette.amberInk,
            secondary = palette.leaf,
            onSecondary = Color.White,
            background = palette.canvas,
            onBackground = palette.ink,
            surface = palette.surface,
            onSurface = palette.ink,
            surfaceVariant = palette.inset,
            onSurfaceVariant = palette.muted,
            outline = palette.borderStrong,
            outlineVariant = palette.border,
            error = palette.danger,
            errorContainer = palette.dangerSoft,
            onErrorContainer = palette.danger,
        )
    }
    CompositionLocalProvider(LocalCrocPalette provides palette) {
        MaterialTheme(colorScheme = scheme, content = content)
    }
}

object CrocIcons {
    private fun strokeIcon(name: String, draw: ImageVector.Builder.() -> Unit): ImageVector =
        ImageVector.Builder(
            name = name,
            defaultWidth = 20.dp,
            defaultHeight = 20.dp,
            viewportWidth = 20f,
            viewportHeight = 20f,
        ).apply(draw).build()

    private fun ImageVector.Builder.linePath(block: androidx.compose.ui.graphics.vector.PathBuilder.() -> Unit) =
        path(
            stroke = SolidColor(Color.Black),
            strokeLineWidth = 1.75f,
            strokeLineCap = StrokeCap.Round,
            strokeLineJoin = StrokeJoin.Round,
            pathBuilder = block,
        )

    val Home by lazy {
        strokeIcon("Home") {
            linePath {
                moveTo(3f, 10.5f); lineTo(10f, 3.5f); lineTo(17f, 10.5f)
                verticalLineTo(17f); horizontalLineTo(12.5f); verticalLineTo(12.5f)
                horizontalLineTo(7.5f); verticalLineTo(17f); horizontalLineTo(3f); close()
            }
        }
    }

    val Transfers by lazy {
        strokeIcon("Transfers") {
            linePath {
                moveTo(6f, 4f); verticalLineTo(15f)
                moveTo(3f, 7f); lineTo(6f, 4f); lineTo(9f, 7f)
                moveTo(14f, 16f); verticalLineTo(5f)
                moveTo(11f, 13f); lineTo(14f, 16f); lineTo(17f, 13f)
            }
        }
    }

    val Settings by lazy {
        strokeIcon("Settings") {
            linePath {
                moveTo(10f, 6.5f)
                curveTo(11.9f, 6.5f, 13.5f, 8.1f, 13.5f, 10f)
                curveTo(13.5f, 11.9f, 11.9f, 13.5f, 10f, 13.5f)
                curveTo(8.1f, 13.5f, 6.5f, 11.9f, 6.5f, 10f)
                curveTo(6.5f, 8.1f, 8.1f, 6.5f, 10f, 6.5f); close()
                moveTo(10f, 2f); verticalLineTo(4f)
                moveTo(10f, 16f); verticalLineTo(18f)
                moveTo(2f, 10f); horizontalLineTo(4f)
                moveTo(16f, 10f); horizontalLineTo(18f)
                moveTo(4.3f, 4.3f); lineTo(5.7f, 5.7f)
                moveTo(14.3f, 14.3f); lineTo(15.7f, 15.7f)
                moveTo(15.7f, 4.3f); lineTo(14.3f, 5.7f)
                moveTo(5.7f, 14.3f); lineTo(4.3f, 15.7f)
            }
        }
    }

    val File by lazy {
        strokeIcon("File") {
            linePath {
                moveTo(5f, 2.5f); horizontalLineTo(11.5f); lineTo(15f, 6f)
                verticalLineTo(17.5f); horizontalLineTo(5f); close()
                moveTo(11.5f, 2.5f); verticalLineTo(6f); horizontalLineTo(15f)
                moveTo(7.5f, 10.5f); horizontalLineTo(12.5f)
                moveTo(7.5f, 13.5f); horizontalLineTo(12.5f)
            }
        }
    }

    val Folder by lazy {
        strokeIcon("Folder") {
            linePath {
                moveTo(2.5f, 5f); horizontalLineTo(8f); lineTo(10f, 7f)
                horizontalLineTo(17.5f); verticalLineTo(16f); horizontalLineTo(2.5f); close()
            }
        }
    }

    val Upload by lazy {
        strokeIcon("Upload") {
            linePath {
                moveTo(10f, 3f); verticalLineTo(12.5f)
                moveTo(6.5f, 6.5f); lineTo(10f, 3f); lineTo(13.5f, 6.5f)
                moveTo(3f, 13f); verticalLineTo(17f); horizontalLineTo(17f); verticalLineTo(13f)
            }
        }
    }

    val Download by lazy {
        strokeIcon("Download") {
            linePath {
                moveTo(10f, 3f); verticalLineTo(13f)
                moveTo(6f, 9f); lineTo(10f, 13f); lineTo(14f, 9f)
                moveTo(3f, 13f); verticalLineTo(16.5f); horizontalLineTo(17f); verticalLineTo(13f)
            }
        }
    }

    val Close by lazy {
        strokeIcon("Close") {
            linePath {
                moveTo(5f, 5f); lineTo(15f, 15f)
                moveTo(15f, 5f); lineTo(5f, 15f)
            }
        }
    }

    val Shield by lazy {
        strokeIcon("Shield") {
            linePath {
                moveTo(10f, 2.5f); lineTo(16f, 5f); verticalLineTo(10f)
                curveTo(16f, 14f, 13f, 16.5f, 10f, 17.5f)
                curveTo(7f, 16.5f, 4f, 14f, 4f, 10f); verticalLineTo(5f); close()
                moveTo(7.5f, 10f); lineTo(9.2f, 11.7f); lineTo(12.8f, 8.1f)
            }
        }
    }

    val Qr by lazy {
        strokeIcon("Qr") {
            linePath {
                moveTo(3f, 3f); horizontalLineTo(8f); verticalLineTo(8f); horizontalLineTo(3f); close()
                moveTo(12f, 3f); horizontalLineTo(17f); verticalLineTo(8f); horizontalLineTo(12f); close()
                moveTo(3f, 12f); horizontalLineTo(8f); verticalLineTo(17f); horizontalLineTo(3f); close()
                moveTo(12f, 12f); horizontalLineTo(14.5f); verticalLineTo(14.5f); horizontalLineTo(12f); close()
                moveTo(15.5f, 15.5f); horizontalLineTo(17f); verticalLineTo(17f); horizontalLineTo(15.5f); close()
                moveTo(17f, 12f); verticalLineTo(13.5f)
                moveTo(12f, 17f); horizontalLineTo(13.5f)
            }
        }
    }

    val Laptop by lazy {
        strokeIcon("Laptop") {
            linePath {
                moveTo(4f, 4.5f); horizontalLineTo(16f); verticalLineTo(13f); horizontalLineTo(4f); close()
                moveTo(2f, 15.5f); horizontalLineTo(18f)
            }
        }
    }

    val Phone by lazy {
        strokeIcon("Phone") {
            linePath {
                moveTo(6f, 2.5f); horizontalLineTo(14f); verticalLineTo(17.5f); horizontalLineTo(6f); close()
                moveTo(9f, 15f); horizontalLineTo(11f)
            }
        }
    }

    val Wifi by lazy {
        strokeIcon("Wifi") {
            linePath {
                moveTo(2.5f, 8.5f); curveTo(6.5f, 4.5f, 13.5f, 4.5f, 17.5f, 8.5f)
                moveTo(5.5f, 11.5f); curveTo(8f, 9f, 12f, 9f, 14.5f, 11.5f)
                moveTo(8.5f, 14.5f); curveTo(9.3f, 13.8f, 10.7f, 13.8f, 11.5f, 14.5f)
                moveTo(10f, 16.5f); lineTo(10.01f, 16.5f)
            }
        }
    }

    val Copy by lazy {
        strokeIcon("Copy") {
            linePath {
                moveTo(7f, 7f); horizontalLineTo(16.5f); verticalLineTo(17f); horizontalLineTo(7f); close()
                moveTo(13f, 7f); verticalLineTo(3.5f); horizontalLineTo(3.5f); verticalLineTo(13f); horizontalLineTo(7f)
            }
        }
    }

    val ArrowLeft by lazy {
        strokeIcon("ArrowLeft") {
            linePath {
                moveTo(16.5f, 10f); horizontalLineTo(4f)
                moveTo(8.5f, 5.5f); lineTo(4f, 10f); lineTo(8.5f, 14.5f)
            }
        }
    }

    val ChevronRight by lazy {
        strokeIcon("ChevronRight") {
            linePath {
                moveTo(7.5f, 5f); lineTo(12.5f, 10f); lineTo(7.5f, 15f)
            }
        }
    }

    val Check by lazy {
        strokeIcon("Check") {
            linePath {
                moveTo(4f, 10.5f); lineTo(8f, 14.5f); lineTo(16f, 6f)
            }
        }
    }

    val Bell by lazy {
        strokeIcon("Bell") {
            linePath {
                moveTo(5f, 13f); verticalLineTo(9f); curveTo(5f, 5.5f, 7.2f, 3.5f, 10f, 3.5f)
                curveTo(12.8f, 3.5f, 15f, 5.5f, 15f, 9f); verticalLineTo(13f)
                lineTo(16.5f, 15f); horizontalLineTo(3.5f); close()
                moveTo(8.5f, 15f); curveTo(8.5f, 16.5f, 11.5f, 16.5f, 11.5f, 15f)
            }
        }
    }

    val Camera by lazy {
        strokeIcon("Camera") {
            linePath {
                moveTo(3f, 6.5f); horizontalLineTo(6.5f); lineTo(8f, 4.5f); horizontalLineTo(12f)
                lineTo(13.5f, 6.5f); horizontalLineTo(17f); verticalLineTo(16f); horizontalLineTo(3f); close()
                moveTo(10f, 8.5f)
                curveTo(11.6f, 8.5f, 12.8f, 9.7f, 12.8f, 11.2f)
                curveTo(12.8f, 12.7f, 11.6f, 14f, 10f, 14f)
                curveTo(8.4f, 14f, 7.2f, 12.7f, 7.2f, 11.2f)
                curveTo(7.2f, 9.7f, 8.4f, 8.5f, 10f, 8.5f); close()
            }
        }
    }

    val Plus by lazy {
        strokeIcon("Plus") {
            linePath {
                moveTo(10f, 4f); verticalLineTo(16f)
                moveTo(4f, 10f); horizontalLineTo(16f)
            }
        }
    }

    val Link by lazy {
        strokeIcon("Link") {
            linePath {
                moveTo(8f, 12f); lineTo(12f, 8f)
                moveTo(6.5f, 10f); lineTo(4.5f, 12f); curveTo(3f, 13.5f, 3f, 15.5f, 4.5f, 16.5f)
                curveTo(5.8f, 17.3f, 7.5f, 17f, 8.5f, 16f); lineTo(10f, 14.5f)
                moveTo(13.5f, 10f); lineTo(15.5f, 8f); curveTo(17f, 6.5f, 17f, 4.5f, 15.5f, 3.5f)
                curveTo(14.2f, 2.7f, 12.5f, 3f, 11.5f, 4f); lineTo(10f, 5.5f)
            }
        }
    }
}
