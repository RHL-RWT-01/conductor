# Design System Master File — Engineering Factory (Minimalist Monochrome)

> **Direction:** Quiet, Swiss-industrial monochrome inspired by Factory.com — 95%+ neutral off-white stone, pure white surfaces, crisp 1px hairlines, and charcoal ink, with desaturated micro-dots strictly reserved for semantic status indication.

## Color System
| Role | Token | Value | Usage |
|---|---|---|---|
| Canvas | `--color-background` | `#F7F7F5` | Warm off-white architectural workspace |
| Primary Surface | `--color-card` | `#FFFFFF` | Hairline-bounded operational panels |
| Recessed Surface | `--color-card-elevated` | `#FAFAF8` | Headers, table heads, neutral tags |
| Primary Ink & CTA | `--color-ink` | `#141413` | Primary typography, buttons, active rails, terminal slabs |
| Structural Hairline | `--color-border` | `#E3E2DC` | Visible 1px matrix dividers |
| Strong Border | `--color-border-strong` | `#C9C7BE` | Inputs, keycaps, blueprint crosshairs |
| Secondary Text | `--color-muted-foreground` | `#6B6A65` | Metadata, timestamps, eyebrows |
| Status Dot: Verified | `--color-ok` | `#3B7257` | Desaturated sage 6px dot only |
| Status Dot: Gate/Warn | `--color-warn` | `#8F6830` | Desaturated ochre 6px dot & thin rule |
| Status Dot: Error | `--color-danger` | `#9B3C3C` | Desaturated clay-red 6px dot & error text |

## Typography & Geometry
- **Type:** Variable `Geist` + `Geist Mono` (`tabular-nums`, tight editorial display tracking).
- **Geometry:** `0px`–`2px` sharp radii, zero drop shadows, flush 1px hairline matrices, `#141413` dark terminal slabs for webhook endpoints, secrets, and raw JSON.
