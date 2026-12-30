// Slots: places in a shared page where another lane can add a card or a
// control without editing the page.
//
// A page declares a slot component once (pages/codes/slots.tsx) and renders it
// where contributions belong. A lane contributes by adding ONE file in the
// page's slots/ directory:
//
//   // pages/codes/slots/delivery.tsx
//   import type { SlotContribution } from '../../../slots'
//   import type { CodeSlotContext } from '../slots'
//   const c: SlotContribution<CodeSlotContext> = {
//     slot: 'cards', order: 20,
//     render: ({ code, canEdit }) => <DeliveryCard code={code} canEdit={canEdit} />,
//   }
//   export default c
//
// A page split into sections (the code editor) passes `section` to the slot;
// a contribution says where it belongs with `section: 'access'`.
//
// Contributions with the same slot render in ascending `order`, then by file
// name. A contribution that throws takes down only its own card.

import { Component, Fragment, type ReactNode } from 'react'

export type SlotContribution<C> = {
  slot: string
  /** Which section of a sectioned page the card lands in (default: the page's first). */
  section?: string
  order?: number
  render: (ctx: C) => ReactNode
}

class Isolate extends Component<{ name: string; children: ReactNode }, { failed: boolean }> {
  state = { failed: false }
  static getDerivedStateFromError() {
    return { failed: true }
  }
  componentDidCatch(e: unknown) {
    console.error(`slot contribution ${this.props.name} failed`, e)
  }
  render() {
    return this.state.failed ? null : this.props.children
  }
}

/** Builds the component for one page's slots from its import.meta.glob result. */
export function makeSlot<C>(modules: Record<string, SlotContribution<C> | SlotContribution<C>[]>) {
  const all = Object.entries(modules)
    .sort(([a], [b]) => a.localeCompare(b))
    .flatMap(([file, m]) => (Array.isArray(m) ? m : [m]).map((c) => ({ file, c })))
    .sort((a, b) => (a.c.order ?? 100) - (b.c.order ?? 100))
  return function Slot({ name, ctx, section, fallback = 'general' }: { name: string; ctx: C; section?: string; fallback?: string }) {
    return (
      <>
        {all
          .filter((x) => x.c.slot === name && (section === undefined || (x.c.section ?? fallback) === section))
          .map((x) => (
            <Isolate key={x.file + name} name={x.file}>
              <Fragment>{x.c.render(ctx)}</Fragment>
            </Isolate>
          ))}
      </>
    )
  }
}
