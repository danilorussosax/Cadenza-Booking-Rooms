module github.com/danilorussosax/Cadenza-Booking-Rooms

go 1.27

// Cartelle del mondo Node da non scandire con ./... : alcuni pacchetti npm
// contengono sorgenti Go (es. flatted) che finirebbero nel build e nei test.
ignore (
	./backend
	./e2e
	./frontend
	./node_modules
)

require (
	github.com/golang-jwt/jwt/v5 v5.3.1
	golang.org/x/crypto v0.59.0
)
