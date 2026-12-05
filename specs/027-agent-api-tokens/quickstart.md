# Quickstart: Agent API Tokens (027)

1. `make run`, sign in, open **API tokens** in the nav (`/settings/tokens`).
2. Create a token named `claude`; copy the `yant_…` value (shown once).
3. Use it:

```bash
export YANT_URL=http://localhost:8080 YANT_TOKEN=yant_xxx
H="Authorization: Bearer $YANT_TOKEN"

curl -s -H "$H" $YANT_URL/api/v1/me
curl -s -H "$H" -X POST $YANT_URL/api/v1/notes \
  -d '{"title":"API test","body":"# Hello\n\n#demo"}'
curl -s -H "$H" $YANT_URL/api/v1/notes/api-test | jq .body

# attach a drawing
D=$(curl -s -H "$H" -X POST $YANT_URL/api/v1/notes/api-test/drawings -d '{"display_name":"Sketch"}')
ID=$(echo "$D" | jq -r .drawing_id)
curl -s -H "$H" -X PUT $YANT_URL/api/v1/notes/api-test/drawings/$ID --data-binary @scene.excalidraw.json
curl -s -H "$H" -X PUT -H 'Content-Type: image/svg+xml' $YANT_URL/api/v1/notes/api-test/drawings/$ID/svg --data-binary @scene.svg
curl -s -H "$H" -X PUT $YANT_URL/api/v1/notes/api-test \
  -d "{\"body\":\"# Hello\n\n$(echo "$D" | jq -r .marker)\n\n#demo\"}"
```

4. Open `/notes/api-test` — inline preview renders; history shows commits by you.
5. Revoke the token → the same curl returns 401.
