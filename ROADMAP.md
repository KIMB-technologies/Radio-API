# Development plan for the GO rewrite

1. Check the documents, especially Agents and Roadmap. Refine them and clarify open questions. Add missing steps.
2. Set up the repo: Go lang default, source directory, ini file, cross build concept, ... (Docker an CI comes later)
3. Start building the webserver layout, environment variables and readers
4. Add the SQL database and structure, keep requirements like im/ export in mind
5. Set up the "1. JSON API (OpenAPI)", focus on the user and admin part
6. Implement the user and admin interfaces with the API endpoints ( "1. JSON API (OpenAPI)" and "2. Web interface")
7. Now add the more general Radio parts, the "1. JSON API (OpenAPI)" and "2. Web interface" for the radio.
8. Do the "3. actual Radio-API", make sure to stick with the exact behavior of the old PHP API