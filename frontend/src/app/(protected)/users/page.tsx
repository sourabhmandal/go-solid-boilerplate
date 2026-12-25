"use client";

import { useState, type FormEvent } from "react";
import { Search, Trash2 } from "lucide-react";
import {
  useDeleteUserById,
  useGetUsers,
  useUpdateUserById,
  useUpdateUserRole,
} from "@/api/user";
import { ConfigGuard } from "@/components/config-guard";
import { useAuth } from "@/hooks/auth";
import { ROLES, type Role, type UserItemResponse } from "@/types";

const PAGE_LIMIT = 10;

function isInactiveStatus(status: string): boolean {
  const upper = status.toUpperCase();
  return upper === "INACTIVE" || upper === "DISABLED";
}

function UsersManagementContent() {
  const { user: currentUser } = useAuth();
  const [searchInput, setSearchInput] = useState("");
  const [appliedSearch, setAppliedSearch] = useState("");
  const [offset, setOffset] = useState(0);
  const [confirmDeleteId, setConfirmDeleteId] = useState<string | null>(null);

  const { data, isLoading, isError, error } = useGetUsers({
    limit: PAGE_LIMIT,
    offset,
    search: appliedSearch,
  });

  const updateUser = useUpdateUserById();
  const updateUserRole = useUpdateUserRole();
  const deleteUser = useDeleteUserById();

  const users = data?.users ?? [];
  const total = data?.total ?? 0;
  const hasNext = Boolean(data?.hasNext);
  const canPrev = offset > 0;

  const handleSearchSubmit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    setOffset(0);
    setAppliedSearch(searchInput.trim());
  };

  const handleToggleStatus = (target: UserItemResponse) => {
    const nextStatus = isInactiveStatus(target.status) ? "ACTIVE" : "INACTIVE";
    updateUser.mutate({ userId: target.id, status: nextStatus });
  };

  const handleRoleChange = (userId: string, role: Role) => {
    updateUserRole.mutate({ userId, role });
  };

  const handleConfirmDelete = (userId: string) => {
    deleteUser.mutate(userId, {
      onSettled: () => setConfirmDeleteId(null),
    });
  };

  return (
    <div className="space-y-5">
      <header className="flex flex-wrap items-end justify-between gap-3 border-b border-border pb-4">
        <div>
          <p className="text-xs font-medium uppercase tracking-wider text-muted-foreground">
            Keycloak UMA Authorization
          </p>
          <h1 className="text-2xl font-semibold tracking-tight">Users</h1>
        </div>

        <search>
          <form onSubmit={handleSearchSubmit} className="flex items-center gap-2">
            <label htmlFor="user-search" className="visually-hidden">
              Search users
            </label>
            <input
              id="user-search"
              type="search"
              name="search"
              value={searchInput}
              onChange={(e) => setSearchInput(e.target.value)}
              placeholder="Search name or email..."
              autoCorrect="off"
              autoCapitalize="none"
              spellCheck={false}
              className="min-h-9 w-56 rounded-md border border-input bg-background px-3 py-1.5 text-sm"
            />
            <button
              type="submit"
              className="inline-flex min-h-9 items-center gap-1.5 rounded-md border border-border px-3 py-1.5 text-xs font-medium hover:bg-accent"
            >
              <Search className="size-3.5" aria-hidden="true" />
              <span>Search</span>
            </button>
          </form>
        </search>
      </header>

      {isError ? (
        <div
          role="alert"
          className="rounded-md border border-destructive/40 bg-destructive/10 p-3 text-sm text-destructive"
        >
          {error?.message || "Failed to load users."}
        </div>
      ) : null}

      <div className="overflow-x-auto rounded-lg border border-border bg-card">
        <table className="w-full border-collapse text-left text-sm">
          <caption className="sr-only">
            Keycloak realm users managed via /api/users endpoints
          </caption>
          <thead className="border-b border-border bg-muted/40 text-xs text-muted-foreground">
            <tr>
              <th scope="col" className="px-4 py-3 font-medium">
                Name
              </th>
              <th scope="col" className="px-4 py-3 font-medium">
                Email
              </th>
              <th scope="col" className="px-4 py-3 font-medium">
                Role
              </th>
              <th scope="col" className="px-4 py-3 font-medium">
                Status
              </th>
              <th scope="col" className="px-4 py-3 text-right font-medium">
                Actions
              </th>
            </tr>
          </thead>
          <tbody className="divide-y divide-border">
            {isLoading ? (
              <tr>
                <td colSpan={5} className="px-4 py-8 text-center text-xs text-muted-foreground">
                  Loading users...
                </td>
              </tr>
            ) : users.length === 0 ? (
              <tr>
                <td colSpan={5} className="px-4 py-8 text-center text-xs text-muted-foreground">
                  No users found.
                </td>
              </tr>
            ) : (
              users.map((item) => {
                const inactive = isInactiveStatus(item.status);
                const isSelf = currentUser?.id === item.id;
                const isConfirming = confirmDeleteId === item.id;

                return (
                  <tr key={item.id} className="hover:bg-muted/20">
                    <td className={`px-4 py-3 font-medium ${inactive ? "line-through opacity-60" : ""}`}>
                      {item.name}
                    </td>
                    <td className="px-4 py-3 text-muted-foreground">{item.email}</td>
                    <td className="px-4 py-3">
                      <ConfigGuard
                        componentKey="user_edit_role"
                        fallback={
                          <span className="rounded bg-secondary px-2 py-0.5 font-mono text-xs">
                            {item.role}
                          </span>
                        }
                      >
                        <label htmlFor={`role-${item.id}`} className="visually-hidden">
                          Role for {item.name}
                        </label>
                        <select
                          id={`role-${item.id}`}
                          value={item.role}
                          disabled={updateUserRole.isPending}
                          onChange={(e) => handleRoleChange(item.id, e.target.value as Role)}
                          className="min-h-8 rounded-md border border-input bg-background px-2 py-1 font-mono text-xs"
                        >
                          {ROLES.map((role) => (
                            <option key={role} value={role}>
                              {role}
                            </option>
                          ))}
                        </select>
                      </ConfigGuard>
                    </td>
                    <td className="px-4 py-3">
                      <ConfigGuard
                        componentKey="user_edit"
                        fallback={
                          <span className="font-mono text-xs text-muted-foreground">
                            {item.status}
                          </span>
                        }
                      >
                        <button
                          type="button"
                          disabled={updateUser.isPending}
                          onClick={() => handleToggleStatus(item)}
                          className="min-h-8 rounded-md border border-border px-2.5 py-1 font-mono text-xs hover:bg-accent disabled:opacity-50"
                        >
                          {item.status}
                        </button>
                      </ConfigGuard>
                    </td>
                    <td className="px-4 py-3 text-right">
                      <ConfigGuard componentKey="user_delete">
                        {isConfirming ? (
                          <div className="inline-flex items-center gap-1.5">
                            <button
                              type="button"
                              disabled={deleteUser.isPending}
                              onClick={() => handleConfirmDelete(item.id)}
                              className="min-h-8 rounded-md bg-destructive px-2.5 py-1 text-xs font-medium text-white hover:opacity-90 disabled:opacity-50"
                            >
                              Confirm
                            </button>
                            <button
                              type="button"
                              disabled={deleteUser.isPending}
                              onClick={() => setConfirmDeleteId(null)}
                              className="min-h-8 rounded-md border border-border px-2 py-1 text-xs hover:bg-accent"
                            >
                              Cancel
                            </button>
                          </div>
                        ) : (
                          <button
                            type="button"
                            disabled={isSelf || deleteUser.isPending}
                            onClick={() => setConfirmDeleteId(item.id)}
                            aria-label={`Delete ${item.name}`}
                            className="inline-flex min-h-8 items-center gap-1 rounded-md px-2.5 py-1 text-xs text-destructive hover:bg-destructive/10 disabled:cursor-not-allowed disabled:opacity-40"
                          >
                            <Trash2 className="size-3.5" aria-hidden="true" />
                            <span>Delete</span>
                          </button>
                        )}
                      </ConfigGuard>
                    </td>
                  </tr>
                );
              })
            )}
          </tbody>
        </table>
      </div>

      <div className="flex items-center justify-between text-xs text-muted-foreground">
        <span>
          Showing {users.length} of {total} user{total === 1 ? "" : "s"}
        </span>
        <div className="flex items-center gap-2">
          <button
            type="button"
            disabled={!canPrev}
            onClick={() => setOffset((prev) => Math.max(0, prev - PAGE_LIMIT))}
            className="min-h-8 rounded-md border border-border px-3 py-1 font-medium text-foreground hover:bg-accent disabled:opacity-40"
          >
            Previous
          </button>
          <button
            type="button"
            disabled={!hasNext}
            onClick={() => setOffset((prev) => prev + PAGE_LIMIT)}
            className="min-h-8 rounded-md border border-border px-3 py-1 font-medium text-foreground hover:bg-accent disabled:opacity-40"
          >
            Next
          </button>
        </div>
      </div>
    </div>
  );
}

export default function UsersPage() {
  return (
    <ConfigGuard
      componentKey="user_list"
      loadingFallback={
        <div className="h-40 animate-pulse rounded-lg bg-muted" aria-busy="true" />
      }
      fallback={
        <div className="rounded-lg border border-border bg-card p-8 text-center space-y-2">
          <h1 className="text-xl font-semibold">Access Denied</h1>
          <p className="text-sm text-muted-foreground">
            Your account does not have the <code className="font-mono text-xs">user_list</code>{" "}
            permission flag enabled.
          </p>
        </div>
      }
    >
      <UsersManagementContent />
    </ConfigGuard>
  );
}
