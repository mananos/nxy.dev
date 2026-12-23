package pi

import (
	"errors"
	"fmt"
)

// ErrNoProvider is why Preflight fails when Pi has no model to talk to.
var ErrNoProvider = errors.New("no hay ningún proveedor configurado")

// fixes says, for each thing that can be missing, what it is and what to run.
var fixes = []struct {
	err  error
	text string
}{
	{ErrNoNode, "Node es el programa con el que corre Pi. Instalalo desde https://nodejs.org (en Windows: winget install OpenJS.NodeJS.LTS) y comprobalo con: node --version"},
	{ErrOldNode, "Node es el programa con el que corre Pi. Actualizalo desde https://nodejs.org (en Windows: winget upgrade OpenJS.NodeJS.LTS) y comprobalo con: node --version"},
	{ErrNoPi, "Pi es el motor con el que nxy habla con tu proveedor. Instalalo con: npm i -g @earendil-works/pi-coding-agent"},
	{ErrOldPi, "Actualizalo con: npm i -g @earendil-works/pi-coding-agent@latest"},
	{ErrNoProvider, "Un proveedor es el servicio de modelos que vas a usar. Configurá uno con: pi auth login <proveedor>, o poné su clave en el entorno. nxy no guarda claves."},
	{ErrNoPermissions, "Sin los permisos no se manda nada. Actualizá Pi con: npm i -g @earendil-works/pi-coding-agent@latest, y comprobá que se pueda escribir en la carpeta de nxy."},
	{ErrNoReply, "Probá de nuevo; si sigue sin contestar, salí con /salir y volvé con: nxy shell --continue"},
	{ErrNoSession, "Esa charla no se puede retomar: abrí una nueva con nxy shell, o elegí otra con nxy shell --resume"},
}

// explain adds to an error how what is missing is solved. errors.Is still
// tells it apart.
func explain(err error) error {
	for _, f := range fixes {
		if errors.Is(err, f.err) {
			return fmt.Errorf("%w\n%s", err, f.text)
		}
	}
	return err
}

// notInstalled is explain for a failure of Locate, which stops at the first
// thing missing: without Pi it looks for node too.
func notInstalled(err error) error {
	if errors.Is(err, ErrNoPi) {
		if _, missing := lookPath("node"); missing != nil {
			return errors.Join(explain(err), explain(fmt.Errorf("%w: %v", ErrNoNode, missing)))
		}
	}
	return explain(err)
}

// Preflight says whether there is a provider to talk to, once Pi is open.
func (s *Session) Preflight() error {
	models, err := s.Models()
	if err == nil && len(models) == 0 {
		return explain(ErrNoProvider)
	}
	return err
}
