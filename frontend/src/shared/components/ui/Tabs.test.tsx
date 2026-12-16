import { useState } from 'react'
import { describe, expect, it } from 'vitest'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { TabPanel, Tabs } from './Tabs'

const ITEMS = [
  { id: 'one', label: 'One' },
  { id: 'two', label: 'Two' },
  { id: 'three', label: 'Three' },
]

function Harness() {
  const [selected, setSelected] = useState('one')
  return (
    <>
      <Tabs label="Sections" idBase="demo" items={ITEMS} selected={selected} onSelect={setSelected} />
      <TabPanel idBase="demo" selected={selected}>{`Panel ${selected}`}</TabPanel>
    </>
  )
}

describe('Tabs', () => {
  it('renders a labelled tablist wired to its panel with a roving tabindex', () => {
    render(<Harness />)
    const tabs = within(screen.getByRole('tablist', { name: 'Sections' })).getAllByRole('tab')
    expect(tabs.map((tab) => tab.textContent)).toEqual(['One', 'Two', 'Three'])
    expect(tabs[0]).toHaveAttribute('aria-selected', 'true')
    expect(tabs[0]).toHaveAttribute('tabindex', '0')
    expect(tabs[1]).toHaveAttribute('aria-selected', 'false')
    expect(tabs[1]).toHaveAttribute('tabindex', '-1')
    const panel = screen.getByRole('tabpanel', { name: 'One' })
    expect(tabs[0]).toHaveAttribute('aria-controls', panel.id)
    expect(panel).toHaveTextContent('Panel one')
  })

  it('selects on click and moves with Left/Right/Home/End, wrapping at the ends', async () => {
    const user = userEvent.setup()
    render(<Harness />)
    const tabs = screen.getAllByRole('tab')
    await user.click(tabs[1])
    expect(tabs[1]).toHaveAttribute('aria-selected', 'true')
    expect(screen.getByRole('tabpanel', { name: 'Two' })).toHaveTextContent('Panel two')

    await user.keyboard('{ArrowRight}')
    expect(tabs[2]).toHaveFocus()
    await user.keyboard('{ArrowRight}')
    expect(tabs[0]).toHaveFocus()
    expect(tabs[0]).toHaveAttribute('aria-selected', 'true')
    await user.keyboard('{ArrowLeft}')
    expect(tabs[2]).toHaveFocus()
    await user.keyboard('{Home}')
    expect(tabs[0]).toHaveFocus()
    await user.keyboard('{End}')
    expect(tabs[2]).toHaveFocus()
    expect(tabs[2]).toHaveAttribute('aria-selected', 'true')
  })

  it('draws an aria-hidden divider before flagged items and keeps keyboard order over tabs only', async () => {
    const user = userEvent.setup()
    render(
      <Tabs
        label="Sections"
        idBase="sep"
        items={[ITEMS[0], ITEMS[1], { ...ITEMS[2], separatorBefore: true }]}
        selected="two"
        onSelect={() => {}}
      />,
    )
    const tablist = screen.getByRole('tablist')
    const dividers = tablist.querySelectorAll('[data-testid="tab-separator"]')
    expect(dividers).toHaveLength(1)
    expect(dividers[0]).toHaveAttribute('aria-hidden', 'true')
    expect(dividers[0].nextElementSibling).toBe(screen.getByRole('tab', { name: 'Three' }))
    expect(within(tablist).getAllByRole('tab')).toHaveLength(3)
    screen.getByRole('tab', { name: 'Two' }).focus()
    await user.keyboard('{ArrowRight}')
    expect(screen.getByRole('tab', { name: 'Three' })).toHaveFocus()
  })

  it('shows a count badge without changing the tab name, spoken through the description', () => {
    render(
      <Tabs
        label="Sections"
        idBase="cnt"
        items={[{ ...ITEMS[0], count: 2, countLabel: '2 pending' }, { ...ITEMS[1], count: 0, countLabel: 'none' }]}
        selected="one"
        onSelect={() => {}}
      />,
    )
    const one = screen.getByRole('tab', { name: 'One' })
    expect(one).toHaveAccessibleDescription('2 pending')
    expect(within(one).getByText('2')).toHaveAttribute('aria-hidden', 'true')
    expect(screen.getByRole('tab', { name: 'Two' })).not.toHaveAccessibleDescription()
  })
})
