# Nouvel an

Qui vient, qui amène quoi, et ce qu'il manque. Pensé pour le téléphone, sans compte : chacun donne son prénom.

- **J'amène…** : chacun écrit librement ce qu'il apporte, que ce soit dans la liste ou pas.
- **Il manque** : une courte liste de base. On ajoute une ligne en l'écrivant, on la vire avec ×, on en prend tout ou partie. Une quantité par personne suit le nombre d'invités.
- **Qui amène quoi** : une carte par personne, avec accompagnants, dodo, places en voiture, allergies. Si quelqu'un annule, ce qu'il prenait dans la liste redevient manquant.
- **Infos** : heure, adresse, nombre prévu, notes.
- **Rappel WhatsApp** : un message tout prêt avec ce qu'il manque.

Technique : un binaire Go sans dépendance, une page HTML embarquée, un fichier JSON. Police Tilt Neon (licence OFL, `neon-OFL.txt`).

## Infos
- Port sur la Pi : 2027
- Image : ghcr.io/romaincpg/nouvel-an
- Publier l'image : pousser un tag `v*`, ou « Run workflow » dans l'onglet Actions
- Déployer : ssh admuser@raspberry "~/deploy.sh nouvel-an"
- Données : `data/nouvel-an.json` (à copier pour sauvegarder, à supprimer pour repartir de zéro)

## Réglages (variables d'environnement)
| Variable | Défaut | Rôle |
|---|---|---|
| `CODE` | vide | Si défini, l'appli demande ce code. Lien direct : `/?code=LE_CODE` |
| `PORT` | `8000` | Port d'écoute |
| `DATA_DIR` | `/data` | Dossier des données |

## En local
`DATA_DIR=./data go run .` ou `docker compose up --build`, puis http://localhost:8000. Tests : `go test ./...`
