# The end-to-end topology's identity provider (test/e2e/idp): the OIDC
# provider the console's connectors federate to in the directory scenarios.
# Built by deploy/build.sh under the e2e tag; a container of its own, never a
# route on this server. BASE_IMAGE as every image here (deploy/README.md).
ARG BASE_IMAGE=debian:stable-slim
FROM ${BASE_IMAGE}
COPY bin/e2e-idp /usr/local/bin/e2e-idp
COPY idp/users.json /etc/idp/users.json
ENTRYPOINT ["/usr/local/bin/e2e-idp"]
