import { test, expect } from '@playwright/test'
import { login, envelope } from '../helpers'

// A careless operator pastes a password that carries a leading/trailing space.
// The account is then created with a DIFFERENT secret than the one typed, so
// signing in with exactly what they pasted fails.
const TYPED_PASSWORD = '  SpaceyPass1!  '

test('user created with a pasted password can sign in with that same password', async ({ page }) => {
  await login(page)

  let createdWith = ''
  await page.route(/\/api\/auth\/users$/, async (route) => {
    if (route.request().method() !== 'POST') return route.fallback()
    const body = route.request().postDataJSON() as { username: string; password: string; role: string }
    createdWith = body.password
    return route.fulfill({
      status: 201,
      contentType: 'application/json',
      body: JSON.stringify(envelope({ id: 'user-spacey', username: body.username.trim(), role: body.role, createdAt: new Date(0).toISOString() })),
    })
  })
  await page.route(/\/api\/auth\/login$/, async (route) => {
    if (route.request().method() !== 'POST') return route.fallback()
    const body = route.request().postDataJSON() as { username: string; password: string }
    if (body.password !== createdWith) {
      return route.fulfill({
        status: 401,
        contentType: 'application/json',
        body: JSON.stringify({ success: false, error: { code: 'INVALID_CREDENTIALS', message: 'Invalid username or password' }, timestamp: new Date(0).toISOString() }),
      })
    }
    return route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify(envelope({ token: 'nrcc-test-token', user: { id: 'user-spacey', username: 'spacey', role: 'viewer' } })),
    })
  })

  await page.goto('/settings/users')
  await page.getByRole('button', { name: 'Add user' }).click()
  const dialog = page.getByRole('dialog')
  await expect(dialog).toBeVisible()
  await dialog.getByLabel('Username').fill('spacey')
  await dialog.getByLabel('Password', { exact: true }).fill(TYPED_PASSWORD)
  await dialog.getByRole('button', { name: 'Create user' }).click()
  await expect(dialog).toBeHidden()

  // The stored secret must be the one the operator typed, so signing in with
  // exactly that password has to work.
  console.log('PASSWORD_SENT=' + JSON.stringify(createdWith))

  // Sign out, then sign in as the new user with exactly the password typed.
  await page.getByRole('button', { name: /Open user menu/ }).click()
  await page.getByRole('menuitem', { name: 'Sign out' }).click()
  await expect(page).toHaveURL(/\/login$/)

  await page.getByLabel('Username').fill('spacey')
  await page.getByLabel('Password').fill(TYPED_PASSWORD)
  await page.getByRole('button', { name: 'Sign in' }).click()
  await expect(page).toHaveURL(/\/overview$/)
})
