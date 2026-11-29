# The stream-unhealthy scenario's gate (test/e2e/gate): a reverse proxy in
# front of control's south-bound listener that refuses only the event stream.
# Built by deploy/build.sh under the e2e tag; BASE_IMAGE as every image here.
ARG BASE_IMAGE=debian:stable-slim
FROM ${BASE_IMAGE}
COPY bin/e2e-gate /usr/local/bin/e2e-gate
ENTRYPOINT ["/usr/local/bin/e2e-gate"]
