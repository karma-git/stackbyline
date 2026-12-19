SwaggerUIBundle({
  dom_id: "#swagger-ui",
  url: "/openapi.yaml",
  validatorUrl: null,
  queryConfigEnabled: false,
  persistAuthorization: false,
  supportedSubmitMethods: ["get"],
  docExpansion: "list",
  defaultModelsExpandDepth: -1,
  deepLinking: true,
  filter: true,
  requestInterceptor(request) {
    const url = new URL(request.url, location.origin);
    if (
      url.origin !== location.origin ||
      (request.method || "GET").toUpperCase() !== "GET"
    ) {
      throw new Error("Only GET requests to this site are supported.");
    }
    return request;
  },
});
