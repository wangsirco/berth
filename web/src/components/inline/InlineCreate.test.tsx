import { fireEvent, render, screen } from '@testing-library/react'
import { expect, it, vi } from 'vitest'
import { InlineCreate } from './InlineCreate'

it('opens in place and hands back what was made', () => {
  const made = vi.fn()
  render(<InlineCreate label="Add one" onCreated={made}>{(done) => <button onClick={() => done('x')}>save</button>}</InlineCreate>)
  fireEvent.click(screen.getByText('Add one'))
  fireEvent.click(screen.getByText('save'))
  expect(made).toHaveBeenCalledWith('x')
  expect(screen.queryByText('save')).toBeNull()
  expect(screen.getByText('Add one')).toBeTruthy()
})
