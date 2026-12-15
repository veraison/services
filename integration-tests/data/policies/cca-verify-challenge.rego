package policy

status = AFFIRMING {
  base64url.decode(session["nonce"]) == base64url.decode(evidence["realm"]["cca-realm-challenge"])
} else =  CONTRAINDICATED
