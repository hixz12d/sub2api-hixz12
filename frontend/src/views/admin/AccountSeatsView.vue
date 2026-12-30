<template>
  <AppLayout>
    <div class="space-y-6">
      <!-- Top Control Card -->
      <div class="card p-4 sm:p-5">
        <div class="flex flex-col gap-4 lg:flex-row lg:items-center lg:justify-between">
          <!-- Group Selector -->
          <div class="flex flex-col gap-2 sm:flex-row sm:items-center">
            <label
              for="account-seats-group-select"
              class="shrink-0 text-sm font-medium text-gray-700 dark:text-gray-300"
            >
              {{ t('accountSeats.groupLabel') }}
            </label>
            <div class="w-full sm:w-72">
              <Select
                id="account-seats-group-select"
                :model-value="selectedGroupId"
                :options="groupOptions"
                :placeholder="t('accountSeats.selectGroup')"
                :disabled="groupsLoading || mutating || groups.length === 0"
                @change="handleGroupSelect"
              >
                <template #selected="{ option }">
                  <span v-if="option" class="flex items-center justify-between gap-2 truncate">
                    <span class="truncate font-medium">{{ option.label }}</span>
                    <span
                      v-if="option.mode"
                      :class="[
                        'shrink-0 rounded-full px-2 py-0.5 text-[11px] font-medium',
                        modeBadgeClass(option.mode as SeatMode)
                      ]"
                    >
                      {{ modeLabel(option.mode as SeatMode) }}
                    </span>
                  </span>
                  <span v-else class="text-gray-400 dark:text-dark-400">
                    {{ t('accountSeats.selectGroup') }}
                  </span>
                </template>
                <template #option="{ option }">
                  <div class="flex min-w-0 flex-1 items-center justify-between gap-2">
                    <span class="truncate font-medium">{{ option.label }}</span>
                    <span class="shrink-0 text-xs text-gray-500 dark:text-dark-400">
                      {{
                        t('accountSeats.groupOptionMeta', {
                          mode: modeLabel(option.mode as SeatMode),
                          count: option.accounts
                        })
                      }}
                    </span>
                  </div>
                </template>
              </Select>
            </div>
          </div>

          <!-- Mode Switcher & Actions -->
          <div class="flex flex-wrap items-center gap-2 sm:gap-3">
            <!-- Mode Segmented Control -->
            <div
              v-if="selectedGroupId"
              class="inline-flex rounded-xl border border-gray-200 bg-gray-100 p-1 dark:border-dark-600 dark:bg-dark-900"
              role="group"
              :aria-label="t('accountSeats.mode.label')"
            >
              <button
                v-for="m in modes"
                :key="m"
                type="button"
                :disabled="loading || mutating || !overview"
                :class="[
                  'rounded-lg px-3 py-1.5 text-sm font-medium transition-colors disabled:cursor-not-allowed disabled:opacity-50',
                  currentMode === m
                    ? modeActiveButtonClass(m)
                    : 'text-gray-600 hover:text-gray-900 dark:text-gray-400 dark:hover:text-gray-100'
                ]"
                @click="requestModeChange(m)"
              >
                {{ modeLabel(m) }}
              </button>
            </div>

            <!-- Replan Button -->
            <button
              type="button"
              class="btn btn-secondary"
              :disabled="loading || mutating || !overview || currentMode === 'off'"
              @click="handleReplan"
            >
              <Icon
                name="sync"
                size="sm"
                class="mr-1.5"
                :class="replanning ? 'animate-spin' : ''"
              />
              {{ replanning ? t('accountSeats.replanning') : t('accountSeats.replan') }}
            </button>

            <!-- Refresh Button -->
            <button
              type="button"
              class="btn btn-secondary"
              :disabled="loading || groupsLoading || mutating"
              :title="t('common.refresh')"
              @click="handleRefresh"
            >
              <Icon
                name="refresh"
                size="md"
                :class="loading || groupsLoading ? 'animate-spin' : ''"
              />
            </button>
          </div>
        </div>

        <!-- One-line Mode Description -->
        <div
          v-if="overview"
          class="mt-3 flex flex-wrap items-center gap-2 border-t border-gray-100 pt-3 text-sm dark:border-dark-700"
        >
          <span
            :class="[
              'inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-xs font-medium',
              modeBadgeClass(currentMode)
            ]"
          >
            <span
              :class="[
                'inline-block h-1.5 w-1.5 rounded-full',
                currentMode === 'on'
                  ? 'bg-emerald-500'
                  : currentMode === 'preview'
                    ? 'bg-amber-500'
                    : 'bg-gray-400 dark:bg-dark-400'
              ]"
            />
            {{ modeLabel(currentMode) }}
          </span>
          <span class="text-gray-600 dark:text-gray-400">
            {{ modeDescription(currentMode) }}
          </span>
        </div>
      </div>

      <!-- Initial Loading -->
      <div
        v-if="groupsLoading || (loading && !overview)"
        class="card flex flex-col items-center justify-center gap-3 py-16"
      >
        <LoadingSpinner size="lg" />
        <p class="text-sm text-gray-500 dark:text-dark-400">{{ t('common.loading') }}</p>
      </div>

      <!-- Error State -->
      <div
        v-else-if="loadError"
        class="card flex flex-col items-center justify-center gap-3 p-10 text-center"
        role="alert"
      >
        <Icon name="exclamationCircle" size="xl" class="text-red-500" />
        <p class="text-sm font-medium text-gray-900 dark:text-white">{{ loadError }}</p>
        <button type="button" class="btn btn-primary btn-sm" @click="handleRefresh">
          {{ t('common.retry') }}
        </button>
      </div>

      <!-- Empty Groups State -->
      <div v-else-if="groups.length === 0" class="card p-6">
        <EmptyState
          :title="t('accountSeats.noGroups')"
          :description="t('accountSeats.noGroupsDesc')"
        />
      </div>

      <!-- Main Content -->
      <template v-else-if="overview">
        <!-- Off Mode Notice -->
        <div
          v-if="currentMode === 'off'"
          class="flex items-start gap-2.5 rounded-xl border border-amber-200 bg-amber-50 px-4 py-3 text-sm text-amber-800 dark:border-amber-500/30 dark:bg-amber-500/10 dark:text-amber-300"
          role="status"
        >
          <Icon name="infoCircle" size="md" class="mt-0.5 shrink-0" />
          <span>{{ t('accountSeats.mode.offNotice') }}</span>
        </div>

        <!-- Summary Row -->
        <div class="grid grid-cols-2 gap-4 lg:grid-cols-4">
          <div class="card p-4">
            <p class="text-xs font-medium text-gray-500 dark:text-dark-400">
              {{ t('accountSeats.summary.accounts') }}
            </p>
            <p class="mt-1 text-2xl font-bold tabular-nums text-gray-900 dark:text-white">
              {{ summary.totalAccounts }}
            </p>
          </div>

          <div class="card p-4">
            <p class="text-xs font-medium text-gray-500 dark:text-dark-400">
              {{ t('accountSeats.summary.idleAccounts') }}
            </p>
            <p class="mt-1 text-2xl font-bold tabular-nums text-gray-900 dark:text-white">
              {{ summary.idleAccounts }}
            </p>
          </div>

          <div class="card p-4">
            <p class="text-xs font-medium text-gray-500 dark:text-dark-400">
              {{ t('accountSeats.summary.users') }}
            </p>
            <p class="mt-1 text-2xl font-bold tabular-nums text-gray-900 dark:text-white">
              {{ summary.totalUsers }}
            </p>
          </div>

          <div
            :class="[
              'card p-4',
              summary.shortHeavyUsers > 0
                ? 'border-amber-300 bg-amber-50/60 dark:border-amber-500/40 dark:bg-amber-500/10'
                : ''
            ]"
          >
            <p class="text-xs font-medium text-gray-500 dark:text-dark-400">
              {{ t('accountSeats.summary.shortHeavy') }}
            </p>
            <div class="mt-1 flex flex-wrap items-baseline gap-2">
              <p
                :class="[
                  'text-2xl font-bold tabular-nums',
                  summary.shortHeavyUsers > 0
                    ? 'text-amber-700 dark:text-amber-300'
                    : 'text-gray-900 dark:text-white'
                ]"
              >
                {{ summary.shortHeavyUsers }}
              </p>
              <span
                v-if="summary.shortHeavyUsers > 0"
                class="inline-flex items-center gap-1 rounded-full bg-amber-100 px-2 py-0.5 text-xs font-medium text-amber-800 dark:bg-amber-500/20 dark:text-amber-200"
              >
                <Icon name="exclamationTriangle" size="xs" />
                {{ t('accountSeats.summary.suggestAddAccounts') }}
              </span>
            </div>
          </div>
        </div>

        <!-- Customers Table Card -->
        <section class="card overflow-hidden">
          <div
            class="flex flex-wrap items-center justify-between gap-3 border-b border-gray-200 px-4 py-3.5 sm:px-5 dark:border-dark-700"
          >
            <div class="flex items-center gap-2">
              <h2 class="text-base font-semibold text-gray-900 dark:text-white">
                {{ t('accountSeats.users.title') }}
              </h2>
              <span
                class="rounded-full bg-gray-100 px-2 py-0.5 text-xs font-medium text-gray-600 dark:bg-dark-700 dark:text-gray-300"
              >
                {{ t('accountSeats.users.count', { count: overview.users.length }) }}
              </span>
            </div>
            <div v-if="overview.users.length > 0" class="relative w-full sm:w-64">
              <Icon
                name="search"
                size="sm"
                class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-gray-400 dark:text-dark-400"
              />
              <input
                v-model.trim="userSearch"
                type="text"
                class="input py-1.5 pl-9 text-sm"
                :placeholder="t('accountSeats.users.searchPlaceholder')"
              />
            </div>
          </div>

          <div class="overflow-x-auto">
            <table class="min-w-[820px] w-full divide-y divide-gray-200 dark:divide-dark-700">
              <thead class="bg-gray-50 dark:bg-dark-900/60">
                <tr>
                  <th
                    scope="col"
                    class="px-4 py-3 text-left text-xs font-medium text-gray-500 dark:text-dark-400"
                  >
                    {{ t('accountSeats.users.colUser') }}
                  </th>
                  <th
                    scope="col"
                    class="px-4 py-3 text-left text-xs font-medium text-gray-500 dark:text-dark-400"
                  >
                    {{ t('accountSeats.users.colType') }}
                  </th>
                  <th
                    scope="col"
                    class="px-4 py-3 text-right text-xs font-medium text-gray-500 dark:text-dark-400"
                  >
                    {{ t('accountSeats.users.colWeeklyUsage') }}
                  </th>
                  <th
                    scope="col"
                    class="px-4 py-3 text-right text-xs font-medium text-gray-500 dark:text-dark-400"
                  >
                    {{ t('accountSeats.users.colSatisfaction') }}
                  </th>
                  <th
                    scope="col"
                    class="px-4 py-3 text-left text-xs font-medium text-gray-500 dark:text-dark-400"
                  >
                    {{ t('accountSeats.users.colSeats') }}
                  </th>
                  <th
                    scope="col"
                    class="px-4 py-3 text-right text-xs font-medium text-gray-500 dark:text-dark-400"
                  >
                    {{ t('accountSeats.users.colActions') }}
                  </th>
                </tr>
              </thead>
              <tbody class="divide-y divide-gray-100 dark:divide-dark-700/70">
                <tr v-if="filteredUsers.length === 0">
                  <td
                    colspan="6"
                    class="px-4 py-10 text-center text-sm text-gray-500 dark:text-dark-400"
                  >
                    {{
                      currentMode === 'off'
                        ? t('accountSeats.users.emptyOff')
                        : userSearch
                          ? t('accountSeats.users.emptySearch')
                          : t('accountSeats.users.empty')
                    }}
                  </td>
                </tr>

                <tr
                  v-for="user in filteredUsers"
                  :key="user.id"
                  class="hover:bg-gray-50/80 dark:hover:bg-dark-700/40"
                >
                  <!-- User -->
                  <td class="whitespace-nowrap px-4 py-3">
                    <div class="text-sm font-medium text-gray-900 dark:text-white">
                      {{ userDisplayName(user) }}
                    </div>
                    <div
                      v-if="user.email && user.username"
                      class="text-xs text-gray-500 dark:text-dark-400"
                    >
                      {{ user.email }}
                    </div>
                  </td>

                  <!-- Type -->
                  <td class="whitespace-nowrap px-4 py-3">
                    <span
                      :class="[
                        'inline-flex items-center rounded-full px-2.5 py-0.5 text-xs font-medium',
                        user.heavy
                          ? 'bg-amber-100 text-amber-800 dark:bg-amber-500/20 dark:text-amber-300'
                          : 'bg-gray-100 text-gray-700 dark:bg-dark-700 dark:text-gray-300'
                      ]"
                    >
                      {{
                        user.heavy
                          ? t('accountSeats.users.typeHeavy')
                          : t('accountSeats.users.typeNormal')
                      }}
                    </span>
                  </td>

                  <!-- 7d Usage -->
                  <td
                    class="whitespace-nowrap px-4 py-3 text-right text-sm tabular-nums text-gray-800 dark:text-gray-200"
                  >
                    {{ formatUsd(user.weekly_usage) }}
                  </td>

                  <!-- Satisfaction -->
                  <td class="whitespace-nowrap px-4 py-3 text-right text-sm tabular-nums">
                    <span
                      v-if="user.heavy"
                      :class="[
                        'font-semibold',
                        user.satisfaction < 0.9
                          ? 'text-amber-600 dark:text-amber-400'
                          : 'text-emerald-600 dark:text-emerald-400'
                      ]"
                    >
                      {{ formatPercent(user.satisfaction) }}
                    </span>
                    <span v-else class="text-gray-400 dark:text-dark-500">-</span>
                  </td>

                  <!-- Seat List -->
                  <td class="px-4 py-3">
                    <div v-if="user.seats.length > 0" class="flex flex-wrap gap-1.5">
                      <div
                        v-for="(seat, idx) in user.seats"
                        :key="`${user.id}-${seat.account_id}`"
                        :class="[
                          'inline-flex items-center gap-1.5 rounded-lg border px-2 py-1 text-xs',
                          seatChipClass(seat.account_id)
                        ]"
                      >
                        <span
                          v-if="idx === 0"
                          class="rounded bg-primary-100 px-1 py-0.5 text-[10px] font-semibold text-primary-700 dark:bg-primary-900/40 dark:text-primary-300"
                        >
                          {{ t('accountSeats.users.primaryTag') }}
                        </span>

                        <span class="font-medium">
                          {{ accountName(seat.account_id) }}
                        </span>

                        <span
                          v-if="seatAccountWarning(seat.account_id)"
                          :class="[
                            'rounded px-1 py-0.5 text-[10px] font-medium',
                            seatAccountWarningClass(seat.account_id)
                          ]"
                        >
                          {{ seatAccountWarning(seat.account_id) }}
                        </span>

                        <span
                          v-if="seat.over_share"
                          class="rounded bg-amber-100 px-1 py-0.5 text-[10px] font-medium text-amber-800 dark:bg-amber-500/20 dark:text-amber-300"
                          :title="t('accountSeats.users.overShareHint')"
                        >
                          {{ t('accountSeats.users.overShare') }}
                        </span>

                        <Icon
                          v-if="seat.locked && currentMode === 'off'"
                          name="lock"
                          size="xs"
                          class="text-amber-600 dark:text-amber-400"
                        />

                        <!-- Inline Lock/Unlock & Remove -->
                        <div
                          v-if="currentMode !== 'off'"
                          class="ml-0.5 flex items-center gap-0.5 border-l border-current/15 pl-1"
                        >
                          <button
                            type="button"
                            class="inline-flex items-center gap-0.5 rounded px-1 py-0.5 transition-colors hover:bg-black/5 disabled:cursor-not-allowed disabled:opacity-40 dark:hover:bg-white/10"
                            :class="
                              seat.locked
                                ? 'text-amber-600 dark:text-amber-400'
                                : 'text-gray-400 hover:text-gray-700 dark:text-dark-400 dark:hover:text-gray-200'
                            "
                            :disabled="mutating"
                            :aria-label="
                              seat.locked
                                ? t('accountSeats.users.unlockTooltip')
                                : t('accountSeats.users.lockTooltip')
                            "
                            :title="
                              seat.locked
                                ? t('accountSeats.users.unlockTooltip')
                                : t('accountSeats.users.lockTooltip')
                            "
                            @click="handleToggleSeatLock(user, seat)"
                          >
                            <Icon name="lock" size="xs" />
                          </button>
                          <button
                            type="button"
                            class="rounded p-0.5 text-gray-400 transition-colors hover:bg-red-100 hover:text-red-600 disabled:cursor-not-allowed disabled:opacity-40 dark:text-dark-400 dark:hover:bg-red-900/30 dark:hover:text-red-400"
                            :disabled="mutating"
                            :aria-label="t('accountSeats.users.removeTooltip')"
                            :title="t('accountSeats.users.removeTooltip')"
                            @click="askRemoveSeat(user, seat)"
                          >
                            <Icon name="x" size="xs" />
                          </button>
                        </div>
                      </div>
                    </div>
                    <span v-else class="text-xs text-gray-400 dark:text-dark-500">
                      {{ t('accountSeats.users.noSeats') }}
                    </span>
                  </td>

                  <!-- Actions -->
                  <td class="whitespace-nowrap px-4 py-3 text-right">
                    <button
                      type="button"
                      class="btn btn-secondary btn-sm"
                      :disabled="mutating || currentMode === 'off'"
                      @click="openAssignDialog(user)"
                    >
                      <Icon name="plus" size="xs" class="mr-1" />
                      {{ t('accountSeats.users.assign') }}
                    </button>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </section>

        <!-- Accounts Table Card -->
        <section class="card overflow-hidden">
          <div
            class="flex flex-wrap items-center justify-between gap-3 border-b border-gray-200 px-4 py-3.5 sm:px-5 dark:border-dark-700"
          >
            <div class="flex items-center gap-2">
              <h2 class="text-base font-semibold text-gray-900 dark:text-white">
                {{ t('accountSeats.accounts.title') }}
              </h2>
              <span
                class="rounded-full bg-gray-100 px-2 py-0.5 text-xs font-medium text-gray-600 dark:bg-dark-700 dark:text-gray-300"
              >
                {{ t('accountSeats.accounts.count', { count: overview.accounts.length }) }}
              </span>
              <span
                v-if="currentMode !== 'off'"
                :class="[
                  'rounded-full px-2 py-0.5 text-xs font-medium',
                  freeSlots > 0
                    ? 'bg-emerald-100 text-emerald-800 dark:bg-emerald-500/20 dark:text-emerald-300'
                    : 'bg-amber-100 text-amber-800 dark:bg-amber-500/20 dark:text-amber-200'
                ]"
                :title="t('accountSeats.accounts.freeSlotsHint', { limit: overview.shared_limit })"
              >
                {{
                  freeSlots > 0
                    ? t('accountSeats.accounts.freeSlots', { count: freeSlots })
                    : t('accountSeats.accounts.noFreeSlots')
                }}
              </span>
            </div>
          </div>

          <div class="overflow-x-auto">
            <table class="min-w-[960px] w-full divide-y divide-gray-200 dark:divide-dark-700">
              <thead class="bg-gray-50 dark:bg-dark-900/60">
                <tr>
                  <th
                    scope="col"
                    class="px-4 py-3 text-left text-xs font-medium text-gray-500 dark:text-dark-400"
                  >
                    {{ t('accountSeats.accounts.colName') }}
                  </th>
                  <th
                    scope="col"
                    class="px-4 py-3 text-left text-xs font-medium text-gray-500 dark:text-dark-400"
                  >
                    {{ t('accountSeats.accounts.colRole') }}
                  </th>
                  <th
                    scope="col"
                    class="px-4 py-3 text-left text-xs font-medium text-gray-500 dark:text-dark-400"
                  >
                    {{ t('accountSeats.accounts.colUsers') }}
                  </th>
                  <th
                    scope="col"
                    class="px-4 py-3 text-left text-xs font-medium text-gray-500 dark:text-dark-400"
                  >
                    {{ t('accountSeats.accounts.colSessionUsage') }}
                  </th>
                  <th
                    scope="col"
                    class="px-4 py-3 text-left text-xs font-medium text-gray-500 dark:text-dark-400"
                  >
                    {{ t('accountSeats.accounts.colWeeklyUsage') }}
                  </th>
                  <th
                    scope="col"
                    class="px-4 py-3 text-right text-xs font-medium text-gray-500 dark:text-dark-400"
                  >
                    {{ t('accountSeats.accounts.colCapacity') }}
                  </th>
                  <th
                    scope="col"
                    class="px-4 py-3 text-left text-xs font-medium text-gray-500 dark:text-dark-400"
                  >
                    {{ t('accountSeats.accounts.colStatus') }}
                  </th>
                  <th
                    scope="col"
                    class="px-4 py-3 text-right text-xs font-medium text-gray-500 dark:text-dark-400"
                  >
                    {{ t('accountSeats.accounts.colActions') }}
                  </th>
                </tr>
              </thead>
              <tbody class="divide-y divide-gray-100 dark:divide-dark-700/70">
                <tr v-if="overview.accounts.length === 0">
                  <td
                    colspan="8"
                    class="px-4 py-10 text-center text-sm text-gray-500 dark:text-dark-400"
                  >
                    {{ t('accountSeats.accounts.empty') }}
                  </td>
                </tr>

                <tr
                  v-for="acc in overview.accounts"
                  :key="acc.id"
                  class="hover:bg-gray-50/80 dark:hover:bg-dark-700/40"
                >
                  <!-- Account Name -->
                  <td class="whitespace-nowrap px-4 py-3">
                    <div class="flex items-center gap-1.5">
                      <span class="text-sm font-medium text-gray-900 dark:text-white">
                        {{ acc.name }}
                      </span>
                      <span
                        v-if="acc.locked"
                        class="inline-flex items-center gap-0.5 rounded bg-amber-100 px-1.5 py-0.5 text-[11px] font-medium text-amber-800 dark:bg-amber-500/20 dark:text-amber-300"
                      >
                        <Icon name="lock" size="xs" />
                        {{ t('accountSeats.accounts.lockedBadge') }}
                      </span>
                    </div>
                  </td>

                  <!-- Role -->
                  <td class="whitespace-nowrap px-4 py-3">
                    <span
                      :class="[
                        'inline-flex items-center rounded-full px-2.5 py-0.5 text-xs font-medium',
                        roleBadgeClass(acc.role)
                      ]"
                    >
                      {{ roleLabel(acc.role) }}
                    </span>
                    <p
                      class="mt-1 text-[11px] tabular-nums text-gray-500 dark:text-dark-400"
                      :title="t('accountSeats.accounts.peopleHint')"
                    >
                      {{
                        acc.role === 'shared'
                          ? t('accountSeats.accounts.peopleLimit', {
                              count: acc.people,
                              limit: overview.shared_limit
                            })
                          : t('accountSeats.accounts.people', { count: acc.people })
                      }}
                    </p>
                  </td>

                  <!-- Assigned Customers -->
                  <td class="px-4 py-3">
                    <div
                      v-if="(accountUsersMap.get(acc.id)?.length ?? 0) > 0"
                      class="flex flex-wrap gap-1"
                    >
                      <span
                        v-for="item in accountUsersMap.get(acc.id)"
                        :key="item.user.id"
                        class="inline-flex items-center gap-1 rounded-md bg-gray-100 px-2 py-0.5 text-xs text-gray-700 dark:bg-dark-700 dark:text-gray-200"
                      >
                        <span>{{ userDisplayName(item.user) }}</span>
                        <Icon
                          v-if="item.locked"
                          name="lock"
                          size="xs"
                          class="text-amber-600 dark:text-amber-400"
                        />
                      </span>
                    </div>
                    <span v-else class="text-xs text-gray-400 dark:text-dark-500">-</span>
                  </td>

                  <!-- 5h Utilization -->
                  <td class="whitespace-nowrap px-4 py-3">
                    <div
                      class="flex w-28 items-center gap-2"
                      :title="resetTooltip(acc.session_reset_at)"
                    >
                      <div class="h-2 flex-1 overflow-hidden rounded-full bg-gray-200 dark:bg-dark-600">
                        <div
                          class="h-full rounded-full transition-all"
                          :class="utilizationBarClass(acc.session_utilization, 0.8)"
                          :style="{ width: `${clampPercent(acc.session_utilization)}%` }"
                        />
                      </div>
                      <span
                        class="w-9 text-right text-xs font-medium tabular-nums"
                        :class="utilizationTextClass(acc.session_utilization, 0.8)"
                      >
                        {{ formatPercent(acc.session_utilization) }}
                      </span>
                    </div>
                  </td>

                  <!-- 7d Utilization -->
                  <td class="whitespace-nowrap px-4 py-3">
                    <div
                      class="flex w-28 items-center gap-2"
                      :title="resetTooltip(acc.weekly_reset_at)"
                    >
                      <div class="h-2 flex-1 overflow-hidden rounded-full bg-gray-200 dark:bg-dark-600">
                        <div
                          class="h-full rounded-full transition-all"
                          :class="utilizationBarClass(acc.weekly_utilization, 0.85)"
                          :style="{ width: `${clampPercent(acc.weekly_utilization)}%` }"
                        />
                      </div>
                      <span
                        class="w-9 text-right text-xs font-medium tabular-nums"
                        :class="utilizationTextClass(acc.weekly_utilization, 0.85)"
                      >
                        {{ formatPercent(acc.weekly_utilization) }}
                      </span>
                    </div>
                  </td>

                  <!-- Weekly Capacity -->
                  <td class="whitespace-nowrap px-4 py-3 text-right text-sm tabular-nums">
                    <span v-if="acc.weekly_capacity > 0" class="text-gray-800 dark:text-gray-200">
                      {{ formatCapacity(acc.weekly_capacity) }}
                    </span>
                    <span v-else class="text-xs text-gray-400 dark:text-dark-400">
                      {{ t('accountSeats.accounts.unmeasured') }}
                    </span>
                  </td>

                  <!-- Status -->
                  <td class="whitespace-nowrap px-4 py-3">
                    <span
                      :class="[
                        'inline-flex items-center rounded-full px-2.5 py-0.5 text-xs font-medium',
                        accountStatus(acc).badgeClass
                      ]"
                      :title="accountStatus(acc).tooltip"
                    >
                      {{ accountStatus(acc).label }}
                    </span>
                  </td>

                  <!-- Actions -->
                  <td class="whitespace-nowrap px-4 py-3 text-right">
                    <div class="inline-flex items-center gap-1.5">
                      <button
                        type="button"
                        class="btn btn-secondary btn-sm"
                        :disabled="mutating || currentMode === 'off'"
                        @click="openRoleDialog(acc)"
                      >
                        {{ t('accountSeats.accounts.changeRole') }}
                      </button>
                      <button
                        type="button"
                        class="btn btn-ghost btn-sm"
                        :disabled="mutating || currentMode === 'off'"
                        @click="handleToggleAccountLock(acc)"
                      >
                        <Icon name="lock" size="xs" class="mr-1" />
                        {{
                          acc.locked
                            ? t('accountSeats.accounts.unlock')
                            : t('accountSeats.accounts.lock')
                        }}
                      </button>
                    </div>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </section>

        <!-- Recent Changes Card -->
        <section class="card overflow-hidden">
          <div
            class="flex items-center justify-between gap-3 border-b border-gray-200 px-4 py-3.5 sm:px-5 dark:border-dark-700"
          >
            <div class="flex items-center gap-2">
              <h2 class="text-base font-semibold text-gray-900 dark:text-white">
                {{ t('accountSeats.events.title') }}
              </h2>
              <span
                v-if="overview.events.length > 0"
                class="rounded-full bg-gray-100 px-2 py-0.5 text-xs font-medium text-gray-600 dark:bg-dark-700 dark:text-gray-300"
              >
                {{ t('accountSeats.events.count', { count: overview.events.length }) }}
              </span>
            </div>
          </div>

          <div class="overflow-x-auto">
            <table class="min-w-[600px] w-full divide-y divide-gray-200 dark:divide-dark-700">
              <thead class="bg-gray-50 dark:bg-dark-900/60">
                <tr>
                  <th
                    scope="col"
                    class="px-4 py-3 text-left text-xs font-medium text-gray-500 dark:text-dark-400"
                  >
                    {{ t('accountSeats.events.colTime') }}
                  </th>
                  <th
                    scope="col"
                    class="px-4 py-3 text-left text-xs font-medium text-gray-500 dark:text-dark-400"
                  >
                    {{ t('accountSeats.events.colAction') }}
                  </th>
                  <th
                    scope="col"
                    class="px-4 py-3 text-left text-xs font-medium text-gray-500 dark:text-dark-400"
                  >
                    {{ t('accountSeats.events.colUser') }}
                  </th>
                  <th
                    scope="col"
                    class="px-4 py-3 text-left text-xs font-medium text-gray-500 dark:text-dark-400"
                  >
                    {{ t('accountSeats.events.colAccount') }}
                  </th>
                </tr>
              </thead>
              <tbody class="divide-y divide-gray-100 dark:divide-dark-700/70">
                <tr v-if="overview.events.length === 0">
                  <td
                    colspan="4"
                    class="px-4 py-8 text-center text-sm text-gray-500 dark:text-dark-400"
                  >
                    {{ t('accountSeats.events.empty') }}
                  </td>
                </tr>

                <tr
                  v-for="ev in overview.events"
                  :key="`${ev.id}-${ev.created_at}-${ev.action}`"
                  class="hover:bg-gray-50/80 dark:hover:bg-dark-700/40"
                >
                  <td
                    class="whitespace-nowrap px-4 py-2.5 text-xs tabular-nums text-gray-500 dark:text-dark-400"
                    :title="formatDateTime(ev.created_at)"
                  >
                    {{ formatDateTime(ev.created_at) }}
                  </td>
                  <td class="whitespace-nowrap px-4 py-2.5">
                    <span
                      :class="[
                        'inline-flex items-center rounded-full px-2.5 py-0.5 text-xs font-medium',
                        eventActionBadgeClass(ev.action)
                      ]"
                    >
                      {{ eventActionLabel(ev.action) }}
                    </span>
                  </td>
                  <td class="whitespace-nowrap px-4 py-2.5 text-sm text-gray-800 dark:text-gray-200">
                    {{ ev.user_id > 0 ? userLabelById(ev.user_id) : '-' }}
                  </td>
                  <td class="whitespace-nowrap px-4 py-2.5 text-sm text-gray-800 dark:text-gray-200">
                    {{ ev.account_id > 0 ? accountName(ev.account_id) : '-' }}
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </section>
      </template>
    </div>

    <!-- Confirm Mode Change Dialog -->
    <ConfirmDialog
      :show="pendingMode !== null"
      :title="modeConfirmTitle"
      :message="modeConfirmMessage"
      :confirm-text="mutating ? t('common.processing') : t('accountSeats.mode.confirmButton')"
      :cancel-text="t('common.cancel')"
      :danger="currentMode === 'on' && pendingMode === 'off'"
      @confirm="confirmModeChange"
      @cancel="pendingMode = null"
    />

    <!-- Confirm Remove Seat Dialog -->
    <ConfirmDialog
      :show="pendingRemove !== null"
      :title="t('accountSeats.users.removeConfirmTitle')"
      :message="removeConfirmMessage"
      :confirm-text="mutating ? t('common.processing') : t('accountSeats.users.remove')"
      :cancel-text="t('common.cancel')"
      danger
      @confirm="confirmRemoveSeat"
      @cancel="pendingRemove = null"
    />

    <!-- Assign Account Dialog -->
    <BaseDialog
      :show="assignTargetUser !== null"
      :title="t('accountSeats.users.assignDialogTitle')"
      width="narrow"
      @close="closeAssignDialog"
    >
      <div v-if="assignTargetUser" class="space-y-4">
        <div>
          <p class="text-xs font-medium text-gray-500 dark:text-dark-400">
            {{ t('accountSeats.users.assignTargetUser') }}
          </p>
          <p class="mt-1 text-sm font-medium text-gray-900 dark:text-white">
            {{ userDisplayName(assignTargetUser) }}
            <span
              v-if="assignTargetUser.username && assignTargetUser.email"
              class="ml-1.5 text-xs font-normal text-gray-500 dark:text-dark-400"
            >
              ({{ assignTargetUser.email }})
            </span>
          </p>
        </div>

        <div>
          <label
            for="assign-account-select"
            class="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-300"
          >
            {{ t('accountSeats.users.assignAccountLabel') }}
          </label>
          <Select
            id="assign-account-select"
            v-model="assignAccountId"
            :options="assignableAccountOptions"
            :placeholder="t('accountSeats.users.assignAccountPlaceholder')"
            :empty-text="t('accountSeats.users.assignNoAvailable')"
            :disabled="mutating || assignableAccountOptions.length === 0"
          />
        </div>

        <p class="text-xs leading-relaxed text-gray-500 dark:text-dark-400">
          {{ t('accountSeats.users.assignHint') }}
        </p>
      </div>

      <template #footer>
        <div class="flex justify-end gap-3">
          <button
            type="button"
            class="btn btn-secondary"
            :disabled="mutating"
            @click="closeAssignDialog"
          >
            {{ t('common.cancel') }}
          </button>
          <button
            type="button"
            class="btn btn-primary"
            :disabled="mutating || !assignAccountId"
            @click="submitAssignSeat"
          >
            {{ mutating ? t('common.processing') : t('accountSeats.users.assignConfirm') }}
          </button>
        </div>
      </template>
    </BaseDialog>

    <!-- Edit Account Role Dialog -->
    <BaseDialog
      :show="editingAccount !== null"
      :title="t('accountSeats.accounts.roleDialogTitle')"
      width="narrow"
      @close="closeRoleDialog"
    >
      <div v-if="editingAccount" class="space-y-4">
        <div>
          <p class="text-xs font-medium text-gray-500 dark:text-dark-400">
            {{ t('accountSeats.accounts.roleTargetAccount') }}
          </p>
          <p class="mt-1 text-sm font-medium text-gray-900 dark:text-white">
            {{ editingAccount.name }}
          </p>
        </div>

        <div>
          <label
            for="edit-account-role-select"
            class="mb-1.5 block text-sm font-medium text-gray-700 dark:text-gray-300"
          >
            {{ t('accountSeats.accounts.roleFieldLabel') }}
          </label>
          <Select
            id="edit-account-role-select"
            v-model="editAccountRole"
            :options="roleOptions"
            :searchable="false"
            :disabled="mutating"
          />
        </div>

        <div class="flex items-start justify-between gap-4 rounded-xl bg-gray-50 p-3 dark:bg-dark-900">
          <div class="min-w-0">
            <p class="text-sm font-medium text-gray-800 dark:text-gray-200">
              {{ t('accountSeats.accounts.roleLockLabel') }}
            </p>
            <p class="mt-0.5 text-xs text-gray-500 dark:text-dark-400">
              {{ t('accountSeats.accounts.roleLockDesc') }}
            </p>
          </div>
          <Toggle v-model="editAccountLocked" />
        </div>

        <p class="text-xs leading-relaxed text-gray-500 dark:text-dark-400">
          {{ t('accountSeats.accounts.roleHint') }}
        </p>
      </div>

      <template #footer>
        <div class="flex justify-end gap-3">
          <button
            type="button"
            class="btn btn-secondary"
            :disabled="mutating"
            @click="closeRoleDialog"
          >
            {{ t('common.cancel') }}
          </button>
          <button
            type="button"
            class="btn btn-primary"
            :disabled="mutating"
            @click="submitEditAccount"
          >
            {{ mutating ? t('common.saving') : t('common.save') }}
          </button>
        </div>
      </template>
    </BaseDialog>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { adminAPI } from '@/api/admin'
import type {
  Seat,
  SeatAccount,
  SeatAccountRole,
  SeatGroup,
  SeatMode,
  SeatOverview,
  SeatUserView
} from '@/api/admin/accountSeats'
import { formatDateTime } from '@/utils/format'
import { extractApiErrorMessage } from '@/utils/apiError'
import AppLayout from '@/components/layout/AppLayout.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Select, { type SelectOption } from '@/components/common/Select.vue'
import Toggle from '@/components/common/Toggle.vue'
import Icon from '@/components/icons/Icon.vue'

const { t, te } = useI18n()
const route = useRoute()
const router = useRouter()
const appStore = useAppStore()

const modes: SeatMode[] = ['off', 'preview', 'on']

const groups = ref<SeatGroup[]>([])
const selectedGroupId = ref<number | null>(null)
const overview = ref<SeatOverview | null>(null)

const groupsLoading = ref(false)
const loading = ref(false)
const mutating = ref(false)
const replanning = ref(false)
const loadError = ref<string | null>(null)
const userSearch = ref('')

// Dialog states
const pendingMode = ref<SeatMode | null>(null)
const pendingRemove = ref<{ user: SeatUserView; seat: Seat } | null>(null)
const assignTargetUser = ref<SeatUserView | null>(null)
const assignAccountId = ref<number | null>(null)
const editingAccount = ref<SeatAccount | null>(null)
const editAccountRole = ref<SeatAccountRole>('')
const editAccountLocked = ref(false)

let groupsAbort: AbortController | null = null
let overviewAbort: AbortController | null = null

const currentMode = computed<SeatMode>(() => overview.value?.group.mode ?? 'off')

const groupOptions = computed<SelectOption[]>(() =>
  groups.value.map((g) => ({
    value: g.id,
    label: g.name,
    mode: g.mode,
    accounts: g.accounts
  }))
)

const accountsMap = computed(() => {
  const map = new Map<number, SeatAccount>()
  for (const acc of overview.value?.accounts ?? []) {
    map.set(acc.id, acc)
  }
  return map
})

const usersMap = computed(() => {
  const map = new Map<number, SeatUserView>()
  for (const user of overview.value?.users ?? []) {
    map.set(user.id, user)
  }
  return map
})

const accountUsersMap = computed(() => {
  const map = new Map<number, Array<{ user: SeatUserView; locked: boolean }>>()
  for (const user of overview.value?.users ?? []) {
    for (const seat of user.seats) {
      let list = map.get(seat.account_id)
      if (!list) {
        list = []
        map.set(seat.account_id, list)
      }
      list.push({ user, locked: seat.locked })
    }
  }
  return map
})

const summary = computed(() => {
  const accounts = overview.value?.accounts ?? []
  const users = overview.value?.users ?? []
  return {
    totalAccounts: accounts.length,
    idleAccounts: accounts.filter((a) => a.role === '' && a.active).length,
    totalUsers: users.length,
    shortHeavyUsers: users.filter((u) => u.heavy && u.satisfaction < 0.9).length
  }
})

// 合用号还能接待的新客户数
const freeSlots = computed(() => {
  const limit = overview.value?.shared_limit ?? 0
  return (overview.value?.accounts ?? [])
    .filter((a) => a.role === 'shared' && a.active && !a.locked)
    .reduce((sum, a) => sum + Math.max(limit - a.people, 0), 0)
})

const filteredUsers = computed(() => {
  const users = overview.value?.users ?? []
  const q = userSearch.value.toLowerCase()
  if (!q) return users
  return users.filter((u) => {
    const name = (u.username || '').toLowerCase()
    const email = (u.email || '').toLowerCase()
    return name.includes(q) || email.includes(q)
  })
})

const assignableAccountOptions = computed<SelectOption[]>(() => {
  const user = assignTargetUser.value
  const accounts = overview.value?.accounts ?? []
  if (!user) return []
  const existing = new Set(user.seats.map((s) => s.account_id))
  return accounts
    .filter((a) => a.active && !existing.has(a.id))
    .map((a) => ({
      value: a.id,
      label: `${a.name} (${roleLabel(a.role)})`
    }))
})

const roleOptions = computed<SelectOption[]>(() => [
  { value: 'shared', label: t('accountSeats.accounts.roleShared') },
  { value: 'dedicated', label: t('accountSeats.accounts.roleDedicated') },
  { value: '', label: t('accountSeats.accounts.roleIdle') }
])

const modeConfirmTitle = computed(() => {
  if (pendingMode.value === 'on') return t('accountSeats.mode.confirmEnableTitle')
  return t('accountSeats.mode.confirmDisableTitle')
})

const modeConfirmMessage = computed(() => {
  if (pendingMode.value === 'on') return t('accountSeats.mode.confirmEnableMessage')
  if (pendingMode.value === 'preview') return t('accountSeats.mode.confirmToPreviewMessage')
  return t('accountSeats.mode.confirmToOffMessage')
})

const removeConfirmMessage = computed(() => {
  if (!pendingRemove.value) return ''
  return t('accountSeats.users.removeConfirmMessage', {
    account: accountName(pendingRemove.value.seat.account_id),
    user: userDisplayName(pendingRemove.value.user)
  })
})

function normalizeOverview(data: SeatOverview): SeatOverview {
  return {
    group: data.group,
    accounts: data.accounts ?? [],
    users: (data.users ?? []).map((u) => ({
      ...u,
      seats: [...(u.seats ?? [])].sort((a, b) => a.position - b.position)
    })),
    events: data.events ?? [],
    user_names: data.user_names ?? {},
    shared_limit: data.shared_limit ?? 0
  }
}

function applyOverview(data: SeatOverview) {
  const normalized = normalizeOverview(data)
  overview.value = normalized
  const idx = groups.value.findIndex((g) => g.id === normalized.group.id)
  if (idx >= 0) {
    groups.value[idx] = { ...groups.value[idx], ...normalized.group }
  }
}

function isAbortError(error: unknown): boolean {
  if (!error || typeof error !== 'object') return false
  const e = error as { name?: string; code?: string }
  return e.name === 'AbortError' || e.code === 'ERR_CANCELED'
}

function parseGroupQuery(): number | null {
  const raw = route.query.group
  const str = Array.isArray(raw) ? raw[0] : raw
  if (!str) return null
  const num = Number(str)
  return Number.isInteger(num) && num > 0 ? num : null
}

function syncGroupQuery(groupId: number) {
  if (parseGroupQuery() === groupId) return
  void router.replace({
    query: {
      ...route.query,
      group: String(groupId)
    }
  })
}

async function loadGroups(preferredGroupId?: number | null) {
  groupsAbort?.abort()
  const controller = new AbortController()
  groupsAbort = controller
  groupsLoading.value = true
  loadError.value = null

  try {
    const list = await adminAPI.accountSeats.listGroups({ signal: controller.signal })
    if (controller.signal.aborted || groupsAbort !== controller) return
    groups.value = list

    if (list.length === 0) {
      selectedGroupId.value = null
      overview.value = null
      return
    }

    const queryId = preferredGroupId ?? parseGroupQuery()
    const matched = queryId ? list.find((g) => g.id === queryId) : undefined
    const chosen = matched ?? list.find((g) => g.mode !== 'off') ?? list[0]
    selectedGroupId.value = chosen.id
    syncGroupQuery(chosen.id)
    await loadOverview(chosen.id)
  } catch (error) {
    if (controller.signal.aborted || groupsAbort !== controller || isAbortError(error)) return
    const msg = extractApiErrorMessage(error, t('accountSeats.loadGroupsFailed'))
    loadError.value = msg
    appStore.showError(msg)
  } finally {
    if (groupsAbort === controller) {
      groupsLoading.value = false
      groupsAbort = null
    }
  }
}

async function loadOverview(groupId: number) {
  overviewAbort?.abort()
  const controller = new AbortController()
  overviewAbort = controller
  loading.value = true
  loadError.value = null

  try {
    const data = await adminAPI.accountSeats.getOverview(groupId, { signal: controller.signal })
    if (controller.signal.aborted || overviewAbort !== controller) return
    applyOverview(data)
  } catch (error) {
    if (controller.signal.aborted || overviewAbort !== controller || isAbortError(error)) return
    const msg = extractApiErrorMessage(error, t('accountSeats.loadOverviewFailed'))
    loadError.value = msg
    appStore.showError(msg)
  } finally {
    if (overviewAbort === controller) {
      loading.value = false
      overviewAbort = null
    }
  }
}

function handleGroupSelect(value: string | number | boolean | null) {
  const id = typeof value === 'number' ? value : Number(value)
  if (!Number.isInteger(id) || id <= 0 || id === selectedGroupId.value) return
  selectedGroupId.value = id
  overview.value = null
  userSearch.value = ''
  syncGroupQuery(id)
  void loadOverview(id)
}

function handleRefresh() {
  if (groups.value.length === 0 || !selectedGroupId.value) {
    void loadGroups()
  } else {
    void loadGroups(selectedGroupId.value)
  }
}

function requestModeChange(target: SeatMode) {
  if (!selectedGroupId.value || mutating.value || target === currentMode.value) return
  if (target === 'on' || currentMode.value === 'on') {
    pendingMode.value = target
  } else {
    void executeModeChange(target)
  }
}

async function confirmModeChange() {
  const target = pendingMode.value
  if (!target || mutating.value) return
  await executeModeChange(target)
  pendingMode.value = null
}

async function executeModeChange(target: SeatMode) {
  const groupId = selectedGroupId.value
  if (!groupId || mutating.value) return
  mutating.value = true
  try {
    const data = await adminAPI.accountSeats.setMode(groupId, target)
    applyOverview(data)
    appStore.showSuccess(t('accountSeats.mode.switched', { mode: modeLabel(target) }))
  } catch (error) {
    appStore.showError(extractApiErrorMessage(error, t('accountSeats.mode.switchFailed')))
  } finally {
    mutating.value = false
  }
}

async function handleReplan() {
  const groupId = selectedGroupId.value
  if (!groupId || mutating.value || currentMode.value === 'off') return
  mutating.value = true
  replanning.value = true
  try {
    const data = await adminAPI.accountSeats.replan(groupId)
    applyOverview(data)
    appStore.showSuccess(t('accountSeats.replanSuccess'))
  } catch (error) {
    appStore.showError(extractApiErrorMessage(error, t('accountSeats.replanFailed')))
  } finally {
    replanning.value = false
    mutating.value = false
  }
}

function openAssignDialog(user: SeatUserView) {
  assignTargetUser.value = user
  assignAccountId.value = null
}

function closeAssignDialog() {
  if (mutating.value) return
  assignTargetUser.value = null
  assignAccountId.value = null
}

async function submitAssignSeat() {
  const groupId = selectedGroupId.value
  const user = assignTargetUser.value
  const accountId = assignAccountId.value
  if (!groupId || !user || !accountId || mutating.value) return

  mutating.value = true
  try {
    const data = await adminAPI.accountSeats.assignSeat(groupId, {
      user_id: user.id,
      account_id: accountId
    })
    applyOverview(data)
    appStore.showSuccess(t('accountSeats.users.assignSuccess'))
    assignTargetUser.value = null
    assignAccountId.value = null
  } catch (error) {
    appStore.showError(extractApiErrorMessage(error, t('accountSeats.users.assignFailed')))
  } finally {
    mutating.value = false
  }
}

function askRemoveSeat(user: SeatUserView, seat: Seat) {
  if (mutating.value) return
  pendingRemove.value = { user, seat }
}

async function confirmRemoveSeat() {
  const groupId = selectedGroupId.value
  const target = pendingRemove.value
  if (!groupId || !target || mutating.value) return

  mutating.value = true
  try {
    const data = await adminAPI.accountSeats.removeSeat(groupId, {
      user_id: target.user.id,
      account_id: target.seat.account_id
    })
    applyOverview(data)
    appStore.showSuccess(t('accountSeats.users.removeSuccess'))
    pendingRemove.value = null
  } catch (error) {
    appStore.showError(extractApiErrorMessage(error, t('accountSeats.users.removeFailed')))
  } finally {
    mutating.value = false
  }
}

async function handleToggleSeatLock(user: SeatUserView, seat: Seat) {
  const groupId = selectedGroupId.value
  if (!groupId || mutating.value) return

  const nextLocked = !seat.locked
  mutating.value = true
  try {
    const data = await adminAPI.accountSeats.lockSeat(groupId, {
      user_id: user.id,
      account_id: seat.account_id,
      locked: nextLocked
    })
    applyOverview(data)
    appStore.showSuccess(
      nextLocked ? t('accountSeats.users.lockSuccess') : t('accountSeats.users.unlockSuccess')
    )
  } catch (error) {
    appStore.showError(extractApiErrorMessage(error, t('accountSeats.users.lockFailed')))
  } finally {
    mutating.value = false
  }
}

function openRoleDialog(acc: SeatAccount) {
  editingAccount.value = acc
  editAccountRole.value = acc.role
  editAccountLocked.value = acc.locked
}

function closeRoleDialog() {
  if (mutating.value) return
  editingAccount.value = null
}

async function submitEditAccount() {
  const groupId = selectedGroupId.value
  const acc = editingAccount.value
  if (!groupId || !acc || mutating.value) return

  mutating.value = true
  try {
    const data = await adminAPI.accountSeats.updateAccount(groupId, {
      account_id: acc.id,
      role: editAccountRole.value,
      locked: editAccountLocked.value
    })
    applyOverview(data)
    appStore.showSuccess(t('accountSeats.accounts.updateSuccess'))
    editingAccount.value = null
  } catch (error) {
    appStore.showError(extractApiErrorMessage(error, t('accountSeats.accounts.updateFailed')))
  } finally {
    mutating.value = false
  }
}

async function handleToggleAccountLock(acc: SeatAccount) {
  const groupId = selectedGroupId.value
  if (!groupId || mutating.value) return

  const nextLocked = !acc.locked
  mutating.value = true
  try {
    const data = await adminAPI.accountSeats.updateAccount(groupId, {
      account_id: acc.id,
      role: acc.role,
      locked: nextLocked
    })
    applyOverview(data)
    appStore.showSuccess(
      nextLocked ? t('accountSeats.accounts.lockSuccess') : t('accountSeats.accounts.unlockSuccess')
    )
  } catch (error) {
    appStore.showError(extractApiErrorMessage(error, t('accountSeats.accounts.updateFailed')))
  } finally {
    mutating.value = false
  }
}

// Formatting & presentation helpers
function modeLabel(mode: SeatMode): string {
  if (mode === 'on') return t('accountSeats.mode.on')
  if (mode === 'preview') return t('accountSeats.mode.preview')
  return t('accountSeats.mode.off')
}

function modeDescription(mode: SeatMode): string {
  if (mode === 'on') return t('accountSeats.mode.descOn')
  if (mode === 'preview') return t('accountSeats.mode.descPreview')
  return t('accountSeats.mode.descOff')
}

function modeBadgeClass(mode: SeatMode): string {
  if (mode === 'on') {
    return 'bg-emerald-100 text-emerald-700 dark:bg-emerald-500/20 dark:text-emerald-300'
  }
  if (mode === 'preview') {
    return 'bg-amber-100 text-amber-700 dark:bg-amber-500/20 dark:text-amber-300'
  }
  return 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-400'
}

function modeActiveButtonClass(mode: SeatMode): string {
  if (mode === 'on') {
    return 'bg-emerald-600 text-white shadow-sm'
  }
  if (mode === 'preview') {
    return 'bg-amber-500 text-white shadow-sm'
  }
  return 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
}

function roleLabel(role: SeatAccountRole): string {
  if (role === 'shared') return t('accountSeats.accounts.roleShared')
  if (role === 'dedicated') return t('accountSeats.accounts.roleDedicated')
  return t('accountSeats.accounts.roleIdle')
}

function roleBadgeClass(role: SeatAccountRole): string {
  if (role === 'shared') {
    return 'bg-blue-100 text-blue-700 dark:bg-blue-500/20 dark:text-blue-300'
  }
  if (role === 'dedicated') {
    return 'bg-primary-100 text-primary-700 dark:bg-primary-500/20 dark:text-primary-300'
  }
  return 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-400'
}

function userDisplayName(user: SeatUserView): string {
  return user.username || user.email || `#${user.id}`
}

function userLabelById(userId: number): string {
  const user = usersMap.value.get(userId)
  return user ? userDisplayName(user) : overview.value?.user_names[userId] || `#${userId}`
}

function accountName(accountId: number): string {
  return accountsMap.value.get(accountId)?.name || `#${accountId}`
}

function formatUsd(value: number): string {
  const n = Number(value ?? 0)
  return `$${n.toFixed(2)}`
}

function formatCapacity(value: number): string {
  const n = Number(value ?? 0)
  if (Number.isInteger(n)) return `$${n}`
  return `$${n.toFixed(2)}`
}

function formatPercent(value: number): string {
  const pct = Math.round(Math.max(0, Number(value ?? 0)) * 100)
  return `${pct}%`
}

function clampPercent(value: number): number {
  return Math.min(100, Math.max(0, Number(value ?? 0) * 100))
}

function utilizationBarClass(value: number, warnThreshold: number): string {
  if (value >= 0.95) return 'bg-red-500'
  if (value >= warnThreshold) return 'bg-amber-500'
  return 'bg-emerald-500'
}

function utilizationTextClass(value: number, warnThreshold: number): string {
  if (value >= 0.95) return 'text-red-600 dark:text-red-400'
  if (value >= warnThreshold) return 'text-amber-600 dark:text-amber-400'
  return 'text-gray-700 dark:text-gray-300'
}

function resetTooltip(resetAt?: string): string {
  if (!resetAt) return t('accountSeats.accounts.noResetTime')
  const formatted = formatDateTime(resetAt)
  return formatted
    ? t('accountSeats.accounts.resetAt', { time: formatted })
    : t('accountSeats.accounts.noResetTime')
}

function formatShortTime(iso: string): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  const now = new Date()
  const sameDay =
    d.getFullYear() === now.getFullYear() &&
    d.getMonth() === now.getMonth() &&
    d.getDate() === now.getDate()
  const hh = String(d.getHours()).padStart(2, '0')
  const mm = String(d.getMinutes()).padStart(2, '0')
  if (sameDay) return `${hh}:${mm}`
  const mo = String(d.getMonth() + 1).padStart(2, '0')
  const day = String(d.getDate()).padStart(2, '0')
  return `${mo}-${day} ${hh}:${mm}`
}

function accountStatus(acc: SeatAccount): { label: string; badgeClass: string; tooltip?: string } {
  if (!acc.active) {
    return {
      label: t('accountSeats.accounts.statusDead'),
      badgeClass: 'bg-red-100 text-red-700 dark:bg-red-500/20 dark:text-red-300'
    }
  }
  if (acc.limited_until) {
    return {
      label: t('accountSeats.accounts.statusLimitedUntil', {
        time: formatShortTime(acc.limited_until)
      }),
      badgeClass: 'bg-amber-100 text-amber-800 dark:bg-amber-500/20 dark:text-amber-300',
      tooltip: formatDateTime(acc.limited_until)
    }
  }
  if (!acc.schedulable) {
    return {
      label: t('accountSeats.accounts.statusStopped'),
      badgeClass: 'bg-gray-200 text-gray-700 dark:bg-dark-600 dark:text-gray-300'
    }
  }
  return {
    label: t('accountSeats.accounts.statusNormal'),
    badgeClass: 'bg-emerald-100 text-emerald-700 dark:bg-emerald-500/20 dark:text-emerald-300'
  }
}

function seatAccountWarning(accountId: number): string {
  const acc = accountsMap.value.get(accountId)
  if (!acc) return ''
  if (!acc.active) return t('accountSeats.accounts.statusDead')
  if (acc.limited_until) return t('accountSeats.accounts.statusLimitedShort')
  if (!acc.schedulable) return t('accountSeats.accounts.statusStopped')
  return ''
}

function seatAccountWarningClass(accountId: number): string {
  const acc = accountsMap.value.get(accountId)
  if (!acc) return ''
  if (!acc.active) return 'bg-red-100 text-red-700 dark:bg-red-500/20 dark:text-red-300'
  if (acc.limited_until) return 'bg-amber-100 text-amber-800 dark:bg-amber-500/20 dark:text-amber-300'
  return 'bg-gray-200 text-gray-700 dark:bg-dark-600 dark:text-gray-300'
}

function seatChipClass(accountId: number): string {
  const acc = accountsMap.value.get(accountId)
  if (acc && !acc.active) {
    return 'border-red-200 bg-red-50 text-red-800 dark:border-red-500/30 dark:bg-red-500/10 dark:text-red-300'
  }
  if (acc && (acc.limited_until || !acc.schedulable)) {
    return 'border-amber-200 bg-amber-50 text-amber-900 dark:border-amber-500/30 dark:bg-amber-500/10 dark:text-amber-200'
  }
  return 'border-gray-200 bg-gray-50 text-gray-800 dark:border-dark-600 dark:bg-dark-700/70 dark:text-gray-200'
}

function eventActionLabel(action: string): string {
  const key = `accountSeats.eventActions.${action}`
  return te(key) ? t(key) : action
}

function eventActionBadgeClass(action: string): string {
  if (action === 'seat_lost' || action === 'account_dead' || action === 'user_gone' || action === 'full') {
    return 'bg-red-100 text-red-700 dark:bg-red-500/20 dark:text-red-300'
  }
  if (action === 'manual_add' || action === 'manual_remove' || action === 'manual_role') {
    return 'bg-primary-100 text-primary-700 dark:bg-primary-500/20 dark:text-primary-300'
  }
  if (action === 'transferred' || action === 'released' || action === 'replaced') {
    return 'bg-amber-100 text-amber-800 dark:bg-amber-500/20 dark:text-amber-300'
  }
  return 'bg-gray-100 text-gray-700 dark:bg-dark-700 dark:text-gray-300'
}

watch(
  () => route.query.group,
  () => {
    const queryId = parseGroupQuery()
    if (!queryId || queryId === selectedGroupId.value) return
    if (groups.value.some((g) => g.id === queryId)) {
      selectedGroupId.value = queryId
      overview.value = null
      void loadOverview(queryId)
    }
  }
)

onMounted(() => {
  void loadGroups()
})

onUnmounted(() => {
  groupsAbort?.abort()
  overviewAbort?.abort()
})
</script>
