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
