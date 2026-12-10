package usersapi

import (
	"bytes"
	"encoding/json"
	"slices"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/authapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Gli utenti escono come User.toSafeJSON della 1.x (authapi.SafeUser: tutte
// le colonne meno i segreti, nell'ordine del modello). Con l'include del
// corso (lista e dettaglio) segue "course", null se manca o è cancellato.

// newUserWithCourse è l'utente con l'include { model: Course, as: 'course' }.
func newUserWithCourse(u tenantdb.User, courses map[int32]tenantdb.Course) authapi.SafeUserWithCourse {
	out := authapi.SafeUserWithCourse{SafeUser: authapi.NewSafeUser(u)}
	if u.CourseId != nil {
		if c, ok := courses[*u.CourseId]; ok {
			cj := authapi.NewCourseJSON(c)
			out.Course = &cj
		}
	}
	return out
}

// userDefaultKeys sono, nell'ordine del modello, gli attributi di User con un
// defaultValue: Sequelize li mette per primi nei dataValues di un'istanza
// nuova, se il chiamante non li indica.
var userDefaultKeys = []string{
	"role", "status", "m365Groups", "isActive", "emailNotifications", "notifyOnConfirmation",
	"notifyOnReminder", "notifyOnCancellation", "notifyOnAnnouncements", "failedLoginAttempts",
	"tokenVersion", "twoFaEnabled", "monteOreBypassDayConstraint",
}

// userSecretKeys sono i campi che toSafeJSON toglie.
var userSecretKeys = []string{
	"passwordHash", "twoFaSecretEncrypted", "twoFaChallenge", "twoFaRecoveryCodes", "botBindingChallenge",
}

// createdUserJSON serializza l'utente appena creato con User.create come la
// 1.x, chiavi comprese nell'ordine dei dataValues dell'istanza:
//
//  1. i default del modello non indicati dal chiamante;
//  2. "id" (null finché non arriva dal database);
//  3. i valori indicati, nell'ordine in cui li passa la rotta (given);
//  4. updatedAt e createdAt, impostati da save();
//  5. le altre colonne restituite da INSERT … RETURNING, nell'ordine della
//     tabella.
func createdUserJSON(u tenantdb.User, given []string) (json.RawMessage, error) {
	safe, err := json.Marshal(authapi.NewSafeUser(u))
	if err != nil {
		return nil, err
	}
	values, order, err := orderedFields(safe)
	if err != nil {
		return nil, err
	}
	var keys []string
	seen := map[string]bool{}
	add := func(k string) {
		if !seen[k] {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	for _, k := range userDefaultKeys {
		if !slices.Contains(given, k) {
			add(k)
		}
	}
	add("id")
	for _, k := range given {
		add(k)
	}
	add("updatedAt")
	add("createdAt")
	for _, k := range order {
		add(k)
	}

	var buf bytes.Buffer
	buf.WriteByte('{')
	first := true
	for _, k := range keys {
		if slices.Contains(userSecretKeys, k) {
			continue
		}
		v, ok := values[k]
		if !ok {
			continue
		}
		if !first {
			buf.WriteByte(',')
		}
		first = false
		kb, _ := json.Marshal(k)
		buf.Write(kb)
		buf.WriteByte(':')
		buf.Write(v)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// orderedFields scompone un oggetto JSON nei suoi campi, conservando l'ordine
// delle chiavi.
func orderedFields(obj []byte) (map[string]json.RawMessage, []string, error) {
	dec := json.NewDecoder(bytes.NewReader(obj))
	if _, err := dec.Token(); err != nil { // {
		return nil, nil, err
	}
	values := map[string]json.RawMessage{}
	var order []string
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, nil, err
		}
		k, _ := t.(string)
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, nil, err
		}
		values[k] = v
		order = append(order, k)
	}
	return values, order, nil
}

// isSelf dice se u è l'admin che fa la richiesta (user.id === req.user.id).
func isSelf(caller auth.User, u tenantdb.User) bool { return caller.ID == int64(u.ID) }
