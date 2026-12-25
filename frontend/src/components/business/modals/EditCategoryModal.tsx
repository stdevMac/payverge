"use client";

import React from "react";
import CategoryForm, { type CategoryFormProps } from "./CategoryForm";

interface EditCategoryModalProps extends CategoryFormProps {
  onUpdateCategory: () => void;
}

export default function EditCategoryModal({
  onUpdateCategory,
  ...form
}: EditCategoryModalProps) {
  const { tString } = form;
  return (
    <CategoryForm
      {...form}
      id="edit-category-form"
      title={tString("categories.editCategory")}
      submitLabel={tString("buttons.updateCategory")}
      discardTitle={tString("discard.changes")}
      discardBody={tString("discard.changesLost")}
      onSubmit={onUpdateCategory}
    />
  );
}
