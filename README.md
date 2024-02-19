# Keybin

https://www.ietf.org/archive/id/draft-bre-openpgp-samples-01.html

## Decision log

1) Uploaded public keys are not allowed to be updated for a given UUID.
2) Data files can be updated at will as long as the key is still valid.
    * This is to facilitate situations where customer wants update to submitted data files.
3) By allowing multiple downloads of the public key, we are exposing ourselves to brute-force attacks.
    * I.e: An HTTP 404 response to a key request versus a HTTP 200 response.
    * Otherwise, temporary connectivity issues might cause the public key to have been deemed "downloaded",
      and thusly requiring the customer to generate a new request, which is inconvenient.
    * This can not be helped since we need to honour (2).
    * Given that we're using UUIDs, the risk can be considered low as long as the total amount
      of active keys are not statistically significant.

## API endpoints and HTTP methods

// GET  / -> HTML Upload page
// POST / -> 302 Location to/<uuid>/
// GET  /<uuid>/ -> HTML Index page
// GET  /static/<files> -> static files
// GET  /<uuid>/key -> Download public key.
// POST /<uuid>/data -> Upload data for uuid.
