# Assembly Line Guided Tour

The guided tour teaches the Assembly Line by walking through a built-in Schematic. It has two tours, one for Tofu and one for agents. Each tour opens a finished example, and each step explains one part of it.

## Start a tour

Open the Assembly Line and select **Take the tour**. Choose the tour that matches what you want to learn.

| Tour | Schematic | Steps |
|------|-----------|-------|
| Tofu basics | `Tutorial: Tofu basics` | 8 |
| Agent basics | `Tutorial: Agent basics` | 9 |

The tours are built-in Schematics, so they are read-only. To change one, duplicate it into your namespace. See [Schematics](schematics.md#built-in-schematics).

## Keyboard controls

Every step can be completed with the keyboard.

| Key | Action |
|-----|--------|
| `Tab` | Move focus to the next control in the step card. |
| `Enter` | Activate the focused control. |
| `ArrowRight` | Go to the next step. |
| `ArrowLeft` | Go to the previous step. |
| `Escape` | Pause the tour. Resume it from the same step. |

On the last step, `ArrowRight` does nothing. Tab to the completion button and press `Enter`.

The step card shows its position as `Step N of M`. The step card is not a modal. The page behind it stays visible and can still be used.

## Sample Jev advice

The Agent basics tour includes a step that shows Jev advice. The advice card has a **Sample** badge. The advice is written for the tour, so it is not a live recommendation for your environment. See [Agent Assemblies](assembly-line-agents.md#jev-advice-and-the-fallback) for live advice.

## Next steps

- [Assembly Line](assembly-line.md): build a Tofu module graph.
- [Agent Assemblies](assembly-line-agents.md): build an agent graph and export it.
