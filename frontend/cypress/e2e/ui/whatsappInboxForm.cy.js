describe('WhatsApp inbox entry points', () => {
  beforeEach(() => {
    cy.viewport(1280, 800)
    cy.login()
  })

  it('does not offer Meta Cloud API credentials when creating an inbox', () => {
    cy.visit('/admin/inboxes/new')
    cy.contains('Email').should('be.visible')
    cy.contains('button', 'WhatsApp').should('not.exist')
    cy.get('input[name="config.phone_number_id"]').should('not.exist')
    cy.get('input[name="config.access_token"]').should('not.exist')
  })

  it('opens WhatsApp account management from the admin sidebar', () => {
    cy.visit('/admin/whatsapp/accounts')
    cy.contains('Connect account').should('be.visible')
    cy.contains('WhatsApp templates').should('not.exist')
  })
})
