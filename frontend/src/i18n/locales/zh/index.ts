import adminAccessKeys from './adminAccessKeys'
import mcp from './mcp'
import landing from './landing'
import common from './common'
import dashboard from './dashboard'
import channelMonitorV2 from './channelMonitorV2'
import batchImage from './batchImage'
import admin from './admin'
import misc from './misc'
import proxyGroups from './proxyGroups'
import userHome from './userHome'
import wallet from './wallet'
import appShell from './appShell'
import authPages from './authPages'
import resetCards from './resetCards'
import userMessages from './userMessages'
import tutorial from './tutorial'
import accountSeats from './accountSeats'

export default {
  adminAccessKeys,
  mcp,
  ...landing,
  ...common,
  ...dashboard,
  ...channelMonitorV2,
  ...batchImage,
  admin,
  ...misc,
  ...proxyGroups,
  ...userHome,
  ...wallet,
  ...appShell,
  ...authPages,
  ...resetCards,
  userMessages,
  ...tutorial,
  accountSeats,
}
