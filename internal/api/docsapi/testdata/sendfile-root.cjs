'use strict';

// Caricato con NODE_OPTIONS=--require nel confronto con la 1.x
// (TestIntegrazioneConfronto1xDocs). res.sendFile con un percorso assoluto
// applica `dotfiles: 'ignore'` a OGNI segmento del percorso: nel worktree
// (…/.claude/worktrees/…) tutti gli screenshot risponderebbero 404. Qui il
// file si passa relativo alla sua cartella (opzione root), così il controllo
// dei file nascosti vale solo per il nome, come su un'installazione con un
// percorso senza cartelle nascoste.

const path = require('node:path');

const express = require(
  require.resolve('express', { paths: [path.join(process.cwd(), 'backend')] }),
);
const sendFile = express.response.sendFile;
express.response.sendFile = function sendFileFromRoot(file, options, callback) {
  if (typeof options === 'function') {
    callback = options;
    options = {};
  }
  return sendFile.call(
    this,
    path.basename(file),
    { ...options, root: path.dirname(file) },
    callback,
  );
};
