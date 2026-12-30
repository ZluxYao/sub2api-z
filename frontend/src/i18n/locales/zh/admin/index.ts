import overview from './overview'
import channels from './channels'
import accounts from './accounts'
import resources from './resources'
import ops from './ops'
import settings from './settings'
import audit from './audit'
import promptAudit from './promptAudit'
import plugins from './plugins'
import accountLifecycle from './accountLifecycle'
import accountMonitor from './accountMonitor'
import costYield from './costYield'
import credentialPool from './credentialPool'

export default {
  ...overview,
  ...channels,
  ...accounts,
  ...resources,
  ...ops,
  ...settings,
  ...audit,
  ...promptAudit,
  ...plugins,
  ...accountLifecycle,
  ...accountMonitor,
  ...costYield,
  ...credentialPool,
}
