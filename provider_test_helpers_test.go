package main

import "agent1337/internal/providerapi"

// CustomProvidersSave is a test-only compatibility helper. Production code
// must use CustomProvidersSaveWithRevision so a stale frontend snapshot can
// never overwrite newer persisted catalog state. Tests that exercise stale
// revisions call CustomProvidersSaveWithRevision directly.
func (a *App) CustomProvidersSave(list []providerapi.CustomProvider) (CustomProvidersView, error) {
	view, err := a.CustomProvidersList()
	if err != nil {
		return CustomProvidersView{}, err
	}
	return a.CustomProvidersSaveWithRevision(CustomProvidersSaveRequest{
		Providers:        list,
		ExpectedRevision: view.Revision,
	})
}
