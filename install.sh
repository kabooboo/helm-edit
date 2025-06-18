#!/bin/bash
git clone --depth=1 https://github.com/kabooboo/helm-edit.git /tmp/helm-edit-$$ \
&& (helm plugin install /tmp/helm-edit-$$ || (helm plugin uninstall edit && helm plugin install /tmp/helm-edit-$$)) \
&& rm -r /tmp/helm-edit-$$
